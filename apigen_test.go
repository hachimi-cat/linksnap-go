package linksnap

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// client.API (api_generated.go) goes through the client's APIClient: the same API key
// (as `ApiKey <key>`) and envelope handling as every hand-written call.
func TestAPISendsPathQueryBodyAndKey(t *testing.T) {
	var got struct {
		method, path, query, auth string
		body                      map[string]any
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method, got.path, got.query = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		got.auth = r.Header.Get("Authorization")
		got.body = nil
		if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
			_ = json.Unmarshal(raw, &got.body)
		}
		_, _ = w.Write([]byte(`{"data":{"id":"lnk_1"},"error":null,"meta":{"requestId":"r"}}`))
	}))
	defer srv.Close()
	c := NewClient(ClientOptions{APIKey: "lsk_live_abc", BaseURL: srv.URL})

	out, err := c.API.LinksCreate(context.Background(), &LinksCreateArgs{URL: "https://example.com", Slug: "spring", Tags: []string{"promo"}})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"id":"lnk_1"}` {
		t.Fatalf("data = %s", out)
	}
	if got.method != "POST" || got.path != "/api/v1/links" || got.auth != "ApiKey lsk_live_abc" {
		t.Fatalf("sent %+v", got)
	}
	if got.body["url"] != "https://example.com" || got.body["slug"] != "spring" || len(got.body["tags"].([]any)) != 1 {
		t.Fatalf("body %v", got.body)
	}

	if _, err := c.API.LinksList(context.Background(), &LinksListArgs{Limit: 5, Tag: "promo"}); err != nil {
		t.Fatal(err)
	}
	if got.method != "GET" || got.query != "limit=5&tag=promo" || got.body != nil {
		t.Fatalf("sent %+v", got)
	}

	if _, err := c.API.LinksGet(context.Background(), "a b"); err != nil {
		t.Fatal(err)
	}
	if got.path != "/api/v1/links/a%20b" {
		t.Fatalf("path %q", got.path)
	}

	// The raw verbs stay on client.API, with the same credentials.
	var raw map[string]any
	if err := c.API.Get(context.Background(), "/api/v1/domains", &raw, nil); err != nil {
		t.Fatal(err)
	}
	if got.path != "/api/v1/domains" || got.auth != "ApiKey lsk_live_abc" || raw["id"] != "lnk_1" {
		t.Fatalf("raw GET sent %+v, decoded %v", got, raw)
	}
}

func TestAPIReportsTheErrorEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"data":null,"error":{"code":"NOT_FOUND","message":"no such link"},"meta":{"requestId":"r"}}`))
	}))
	defer srv.Close()
	c := NewClient(ClientOptions{APIKey: "lsk_live_abc", BaseURL: srv.URL})
	_, err := c.API.LinksGet(context.Background(), "missing")
	e, ok := err.(*Error)
	if !ok || e.Status != 404 || e.Code != "NOT_FOUND" {
		t.Fatalf("err = %#v", err)
	}
}

// The server reads a LinkSnap API key as `ApiKey lsk_…`; a session or OIDC access token
// goes as `Bearer`.
func TestCredentialHeaders(t *testing.T) {
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data":[],"error":null,"meta":{"requestId":"r"}}`))
	}))
	defer srv.Close()
	c := NewClient(ClientOptions{APIKey: "lsk_live_abc", BaseURL: srv.URL})
	ctx := context.Background()
	_, _ = c.Tags.List(ctx, "")
	_, _ = c.Tags.List(ctx, "lsk_test_xyz")
	_, _ = c.Tags.List(ctx, "eyJhbGciOi.jwt")
	want := []string{"ApiKey lsk_live_abc", "ApiKey lsk_test_xyz", "Bearer eyJhbGciOi.jwt"}
	for i := range want {
		if i >= len(auth) || auth[i] != want[i] {
			t.Fatalf("authorization headers = %q, want %q", auth, want)
		}
	}
}
