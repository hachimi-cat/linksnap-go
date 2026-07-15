package linksnap

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// DiscoveryDocument is the subset of the OIDC discovery JSON the SDK
// cares about. Mirrors the Python SDK's `DiscoveryDocument`.
type DiscoveryDocument struct {
	Issuer                      string `json:"issuer"`
	DeviceAuthorizationEndpoint string `json:"device_authorization_endpoint"`
	TokenEndpoint               string `json:"token_endpoint"`
	JWKSURI                     string `json:"jwks_uri"`
	AuthorizationEndpoint       string `json:"authorization_endpoint,omitempty"`
	UserInfoEndpoint            string `json:"userinfo_endpoint,omitempty"`
	EndSessionEndpoint          string `json:"end_session_endpoint,omitempty"`
}

// DeviceFlowStart is the result of starting an RFC 8628 device-code flow.
type DeviceFlowStart struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete,omitempty"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// DeviceTokens is the result of a successful /token call.
// ExpiresAt is unix epoch seconds (computed locally from `expires_in`).
type DeviceTokens struct {
	AccessToken  string
	ExpiresAt    int64
	TokenType    string
	RefreshToken string
	Scope        string
}

type tokenResponseRaw struct {
	AccessToken  string `json:"access_token"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

// ─── Discovery cache ───────────────────────────────────────────────────

var (
	discoveryMu    sync.Mutex
	discoveryCache = map[string]*DiscoveryDocument{}
)

// ClearDiscoveryCache resets the in-process discovery cache (test seam).
func ClearDiscoveryCache() {
	discoveryMu.Lock()
	defer discoveryMu.Unlock()
	discoveryCache = map[string]*DiscoveryDocument{}
}

// FetchDiscovery loads `<issuer>/.well-known/openid-configuration` (and
// caches it for the process lifetime). Pass a non-nil `httpClient` to
// override the default.
func FetchDiscovery(ctx context.Context, issuer string, httpClient *http.Client) (*DiscoveryDocument, error) {
	issuer = strings.TrimRight(issuer, "/")
	discoveryMu.Lock()
	if d, ok := discoveryCache[issuer]; ok {
		discoveryMu.Unlock()
		return d, nil
	}
	discoveryMu.Unlock()

	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, newErr("DISCOVERY_FAILED", "OIDC discovery network error: "+err.Error())
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return nil, newErr("DISCOVERY_FAILED", fmt.Sprintf("OIDC discovery failed: %d", res.StatusCode))
	}
	var doc DiscoveryDocument
	if err := json.NewDecoder(res.Body).Decode(&doc); err != nil {
		return nil, newErr("DISCOVERY_FAILED", err.Error())
	}
	if doc.DeviceAuthorizationEndpoint == "" || doc.TokenEndpoint == "" {
		return nil, newErr("DISCOVERY_INCOMPLETE", "OIDC discovery missing required endpoints")
	}
	discoveryMu.Lock()
	discoveryCache[issuer] = &doc
	discoveryMu.Unlock()
	return &doc, nil
}

// StartDeviceFlowOptions parameterizes StartDeviceFlow.
type StartDeviceFlowOptions struct {
	Issuer     string
	ClientID   string
	Scope      string
	HTTPClient *http.Client
}

// StartDeviceFlow kicks off the RFC 8628 device authorization grant.
func StartDeviceFlow(ctx context.Context, opts StartDeviceFlowOptions) (*DeviceFlowStart, error) {
	disco, err := FetchDiscovery(ctx, opts.Issuer, opts.HTTPClient)
	if err != nil {
		return nil, err
	}
	body := url.Values{"client_id": {opts.ClientID}}
	if opts.Scope != "" {
		body.Set("scope", opts.Scope)
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, disco.DeviceAuthorizationEndpoint, strings.NewReader(body.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, newErr("DEVICE_AUTH_NETWORK_ERROR", err.Error())
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 400 {
		return nil, newErr("DEVICE_AUTH_FAILED", fmt.Sprintf("%d: %s", res.StatusCode, string(raw)))
	}
	var out DeviceFlowStart
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, newErr("DEVICE_AUTH_FAILED", err.Error())
	}
	if out.Interval == 0 {
		out.Interval = 5
	}
	return &out, nil
}

// PollDeviceTokenOptions parameterizes PollDeviceToken.
type PollDeviceTokenOptions struct {
	Issuer     string
	ClientID   string
	DeviceCode string
	Interval   int // seconds — defaults to 5
	OnPending  func()
	HTTPClient *http.Client
	Sleep      func(time.Duration) // test seam
}

// PollDeviceToken polls the token endpoint per RFC 8628 §3.4 until the
// user approves, denies, or the code expires. Honors `slow_down`.
func PollDeviceToken(ctx context.Context, opts PollDeviceTokenOptions) (*DeviceTokens, error) {
	disco, err := FetchDiscovery(ctx, opts.Issuer, opts.HTTPClient)
	if err != nil {
		return nil, err
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	sleep := opts.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	cur := opts.Interval
	if cur <= 0 {
		cur = 5
	}
	for {
		select {
		case <-ctx.Done():
			return nil, newErr("CONTEXT_CANCELED", ctx.Err().Error())
		default:
		}
		sleep(time.Duration(cur) * time.Second)
		body := url.Values{
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
			"device_code": {opts.DeviceCode},
			"client_id":   {opts.ClientID},
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, disco.TokenEndpoint, strings.NewReader(body.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := httpClient.Do(req)
		if err != nil {
			return nil, newErr("DEVICE_TOKEN_NETWORK_ERROR", err.Error())
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		if res.StatusCode < 400 {
			return tokensFromJSON(raw)
		}
		errCode, _ := parsed["error"].(string)
		switch errCode {
		case "authorization_pending":
			if opts.OnPending != nil {
				opts.OnPending()
			}
			continue
		case "slow_down":
			cur += 5
			continue
		case "expired_token":
			return nil, newErr("DEVICE_CODE_EXPIRED", "device code expired before approval")
		case "access_denied":
			return nil, newErr("ACCESS_DENIED", "user denied authorization")
		}
		desc, _ := parsed["error_description"].(string)
		if desc == "" {
			desc = "token request failed"
		}
		code := errCode
		if code == "" {
			code = "TOKEN_FAILED"
		}
		return nil, newErr(strings.ToUpper(code), desc)
	}
}

// RefreshAccessTokenOptions parameterizes RefreshAccessToken.
type RefreshAccessTokenOptions struct {
	Issuer       string
	ClientID     string
	RefreshToken string
	Scope        string
	HTTPClient   *http.Client
}

// RefreshAccessToken exchanges a refresh token for a new access token.
// If the server omits a new refresh token, the original is preserved
// (per RFC 6749 §6).
func RefreshAccessToken(ctx context.Context, opts RefreshAccessTokenOptions) (*DeviceTokens, error) {
	disco, err := FetchDiscovery(ctx, opts.Issuer, opts.HTTPClient)
	if err != nil {
		return nil, err
	}
	body := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {opts.RefreshToken},
		"client_id":     {opts.ClientID},
	}
	if opts.Scope != "" {
		body.Set("scope", opts.Scope)
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, disco.TokenEndpoint, strings.NewReader(body.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, newErr("REFRESH_NETWORK_ERROR", err.Error())
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 400 {
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		code, _ := parsed["error"].(string)
		desc, _ := parsed["error_description"].(string)
		if code == "" {
			code = "REFRESH_FAILED"
		}
		if desc == "" {
			desc = "refresh failed"
		}
		return nil, newErr(strings.ToUpper(code), desc)
	}
	tokens, err := tokensFromJSON(raw)
	if err != nil {
		return nil, err
	}
	if tokens.RefreshToken == "" {
		tokens.RefreshToken = opts.RefreshToken
	}
	return tokens, nil
}

func tokensFromJSON(raw []byte) (*DeviceTokens, error) {
	var r tokenResponseRaw
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, newErr("TOKEN_DECODE_FAILED", err.Error())
	}
	if r.AccessToken == "" {
		return nil, newErr("TOKEN_DECODE_FAILED", "response missing access_token")
	}
	expiresIn := r.ExpiresIn
	if expiresIn == 0 {
		expiresIn = 3600
	}
	tt := r.TokenType
	if tt == "" {
		tt = "Bearer"
	}
	return &DeviceTokens{
		AccessToken:  r.AccessToken,
		ExpiresAt:    time.Now().Unix() + int64(expiresIn),
		TokenType:    tt,
		RefreshToken: r.RefreshToken,
		Scope:        r.Scope,
	}, nil
}
