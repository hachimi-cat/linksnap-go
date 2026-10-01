package linksnap

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// APIClient is the typed HTTP client every resource calls into. Mirrors
// the Python SDK's ApiClient: Bearer auth (an API key as `ApiKey <key>`), proactive refresh, reactive
// single retry on 401 with a refresh in between, Forjio envelope
// (data/error/meta) unwrap.
type APIClient struct {
	BaseURL          string
	Session          *Session
	HTTP             *http.Client
	RefreshBufferSec int64
	// DefaultToken is used when no Session is set and the caller did not pass a
	// per-call token. Typically the workspace's API key (sent as `ApiKey <key>`).
	DefaultToken string
}

// APIClientOptions configures NewAPIClient.
type APIClientOptions struct {
	BaseURL          string
	Session          *Session
	HTTP             *http.Client
	RefreshBufferSec int64
	DefaultToken     string
}

// NewAPIClient builds an APIClient with sensible defaults.
func NewAPIClient(opts APIClientOptions) *APIClient {
	c := &APIClient{
		BaseURL:          strings.TrimRight(opts.BaseURL, "/"),
		Session:          opts.Session,
		HTTP:             opts.HTTP,
		RefreshBufferSec: opts.RefreshBufferSec,
		DefaultToken:     opts.DefaultToken,
	}
	if c.HTTP == nil {
		c.HTTP = http.DefaultClient
	}
	if c.RefreshBufferSec == 0 {
		c.RefreshBufferSec = 300
	}
	return c
}

// RequestOptions tunes a single Do call.
type RequestOptions struct {
	Query   map[string]any
	Headers map[string]string
	// AuthToken overrides the client-level Bearer for this single call.
	// Empty means "use session / default".
	AuthToken string
}

// Get sends a GET and decodes the JSON `data` payload into out (out may be nil).
func (c *APIClient) Get(ctx context.Context, path string, out any, opts *RequestOptions) error {
	return c.Do(ctx, http.MethodGet, path, nil, out, opts)
}

// Post sends a POST with a JSON body and decodes the JSON `data` payload into out.
func (c *APIClient) Post(ctx context.Context, path string, body, out any, opts *RequestOptions) error {
	return c.Do(ctx, http.MethodPost, path, body, out, opts)
}

// Patch sends a PATCH.
func (c *APIClient) Patch(ctx context.Context, path string, body, out any, opts *RequestOptions) error {
	return c.Do(ctx, http.MethodPatch, path, body, out, opts)
}

// Put sends a PUT.
func (c *APIClient) Put(ctx context.Context, path string, body, out any, opts *RequestOptions) error {
	return c.Do(ctx, http.MethodPut, path, body, out, opts)
}

// Delete sends a DELETE.
func (c *APIClient) Delete(ctx context.Context, path string, out any, opts *RequestOptions) error {
	return c.Do(ctx, http.MethodDelete, path, nil, out, opts)
}

// Do is the lower-level entry point. Handles proactive refresh + reactive
// 401 retry and envelope unwrap.
func (c *APIClient) Do(ctx context.Context, method, path string, body, out any, opts *RequestOptions) error {
	if opts == nil {
		opts = &RequestOptions{}
	}
	// Proactive refresh
	if c.Session != nil && opts.AuthToken == "" && c.Session.WillExpireSoon(c.RefreshBufferSec) {
		_ = c.Session.Refresh(ctx)
	}
	res, raw, err := c.send(ctx, method, path, body, opts)
	if err != nil {
		return err
	}
	// Reactive 401 retry
	if res.StatusCode == http.StatusUnauthorized && c.Session != nil && opts.AuthToken == "" {
		if rerr := c.Session.Refresh(ctx); rerr == nil {
			res, raw, err = c.send(ctx, method, path, body, opts)
			if err != nil {
				return err
			}
		}
	}
	return c.unwrap(res, raw, out)
}

func (c *APIClient) send(ctx context.Context, method, path string, body any, opts *RequestOptions) (*http.Response, []byte, error) {
	u := path
	if !strings.HasPrefix(strings.ToLower(path), "http://") && !strings.HasPrefix(strings.ToLower(path), "https://") {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		u = c.BaseURL + path
	}
	if len(opts.Query) > 0 {
		q := url.Values{}
		for k, v := range opts.Query {
			if v == nil {
				continue
			}
			switch x := v.(type) {
			case string:
				if x == "" {
					continue
				}
				q.Set(k, x)
			case bool:
				q.Set(k, fmt.Sprintf("%t", x))
			case int:
				q.Set(k, fmt.Sprintf("%d", x))
			case int64:
				q.Set(k, fmt.Sprintf("%d", x))
			case float64:
				q.Set(k, fmt.Sprintf("%v", x))
			default:
				q.Set(k, fmt.Sprintf("%v", v))
			}
		}
		if encoded := q.Encode(); encoded != "" {
			if strings.Contains(u, "?") {
				u += "&" + encoded
			} else {
				u += "?" + encoded
			}
		}
	}
	var reqBody io.Reader
	contentType := ""
	if raw, ok := body.(rawBody); ok {
		reqBody = bytes.NewReader(raw.data)
		contentType = raw.contentType
	} else if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, nil, newErr("SERIALIZE_FAILED", err.Error())
		}
		reqBody = bytes.NewReader(buf)
		contentType = "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reqBody)
	if err != nil {
		return nil, nil, newErr("REQUEST_BUILD_FAILED", err.Error())
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range opts.Headers {
		req.Header.Set(k, v)
	}
	token := opts.AuthToken
	if token == "" {
		if c.Session != nil {
			token = c.Session.AccessToken()
		}
		if token == "" {
			token = c.DefaultToken
		}
	}
	if token != "" {
		req.Header.Set("Authorization", authorizationHeader(token))
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, newErr("NETWORK_ERROR", err.Error())
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res, raw, nil
}

// rawBody is a request body sent as it is under its own Content-Type (a multipart file
// upload) instead of as JSON. Its bytes are read afresh on each attempt, so the 401 retry
// sends the same body.
type rawBody struct {
	contentType string
	data        []byte
}

// authorizationHeader sends a LinkSnap API key (lsk_live_… / lsk_test_…) as
// `ApiKey <key>`, which is what the server reads, and a session / OIDC access token as
// `Bearer <token>`.
func authorizationHeader(token string) string {
	if strings.HasPrefix(token, "lsk_") {
		return "ApiKey " + token
	}
	return "Bearer " + token
}

// envelope is the standard Forjio `{data, error, meta}` wrapper.
type envelope struct {
	Data  json.RawMessage `json:"data"`
	Error *envelopeError  `json:"error"`
	Meta  *envelopeMeta   `json:"meta"`
}

type envelopeError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

type envelopeMeta struct {
	RequestID  string `json:"requestId,omitempty"`
	NextCursor string `json:"nextCursor,omitempty"`
}

func (c *APIClient) unwrap(res *http.Response, raw []byte, out any) error {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		if res.StatusCode >= 400 {
			return newHTTPErr("HTTP_ERROR", res.Status, res.StatusCode)
		}
		return nil
	}
	// Try the Forjio envelope shape first.
	var env envelope
	if err := json.Unmarshal(raw, &env); err == nil && (env.Error != nil || len(env.Data) > 0 || env.Meta != nil) {
		// Only treat it as an envelope if at least one of the fields was
		// present in the original JSON — guard with a peek.
		var probe map[string]json.RawMessage
		if perr := json.Unmarshal(raw, &probe); perr == nil {
			_, hasData := probe["data"]
			_, hasError := probe["error"]
			_, hasMeta := probe["meta"]
			if hasData || hasError || hasMeta {
				if env.Error != nil && (env.Error.Code != "" || env.Error.Message != "") {
					e := &Error{
						Code:    env.Error.Code,
						Message: env.Error.Message,
						Status:  res.StatusCode,
						Details: env.Error.Details,
					}
					if e.Code == "" {
						e.Code = "UNKNOWN"
					}
					if env.Meta != nil {
						e.RequestID = env.Meta.RequestID
					}
					return e
				}
				if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
					if err := json.Unmarshal(env.Data, out); err != nil {
						return newHTTPErr("INVALID_RESPONSE", err.Error(), res.StatusCode)
					}
				}
				return nil
			}
		}
	}
	// Non-envelope response.
	if res.StatusCode >= 400 {
		return newHTTPErr("HTTP_ERROR", text, res.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return newHTTPErr("INVALID_RESPONSE", err.Error(), res.StatusCode)
		}
	}
	return nil
}
