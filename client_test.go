package linksnap

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ─── helpers ──────────────────────────────────────────────────────────

// envelopeWrap is the shape every Forjio backend returns.
func envelopeWrap(data any) []byte {
	b, _ := json.Marshal(map[string]any{
		"data":  data,
		"error": nil,
		"meta":  map[string]any{"requestId": "req_test_1"},
	})
	return b
}

// envelopeErrorJSON returns a Forjio envelope error.
func envelopeErrorJSON(code, msg string) []byte {
	b, _ := json.Marshal(map[string]any{
		"data":  nil,
		"error": map[string]any{"code": code, "message": msg},
		"meta":  map[string]any{"requestId": "req_test_err"},
	})
	return b
}

func newTestClient(t *testing.T, h http.HandlerFunc, apiKey string) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	c := NewClient(ClientOptions{BaseURL: srv.URL, APIKey: apiKey})
	return c, srv
}

// ─── Construction ─────────────────────────────────────────────────────

func TestNewClient_Defaults(t *testing.T) {
	c := NewClient(ClientOptions{})
	if c.BaseURL != "https://linksnap.forjio.com" {
		t.Fatalf("default base URL = %q, want https://linksnap.forjio.com", c.BaseURL)
	}
	if c.API == nil || c.Raw == nil || c.Links == nil || c.Stats == nil || c.QR == nil ||
		c.Tags == nil || c.Domains == nil || c.Billing == nil ||
		c.Workspace == nil || c.Workspace.Members == nil ||
		c.APIKeys == nil || c.Account == nil {
		t.Fatal("client resources not initialised")
	}
}

func TestNewClient_TrimsTrailingSlash(t *testing.T) {
	c := NewClient(ClientOptions{BaseURL: "https://api.example.com/"})
	if c.Raw.BaseURL != "https://api.example.com" {
		t.Fatalf("trailing slash not trimmed: %q", c.Raw.BaseURL)
	}
}

// ─── Auth header injection ────────────────────────────────────────────

func TestAPIKeyInjectedAsBearer(t *testing.T) {
	var got string
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.Write(envelopeWrap(map[string]any{"status": "ok"}))
	}, "sk_live_xyz")
	defer srv.Close()

	if _, err := c.Account.Me(context.Background(), ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "Bearer sk_live_xyz" {
		t.Fatalf("authorization header = %q, want Bearer sk_live_xyz", got)
	}
}

func TestPerCallAuthTokenOverridesAPIKey(t *testing.T) {
	var got string
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.Write(envelopeWrap(map[string]any{"status": "ok"}))
	}, "sk_live_static")
	defer srv.Close()

	if _, err := c.Account.Me(context.Background(), "ephemeral_token"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "Bearer ephemeral_token" {
		t.Fatalf("authorization header = %q, want Bearer ephemeral_token", got)
	}
}

func TestSessionTokenInjected(t *testing.T) {
	var got string
	sess := NewSession(SessionOptions{
		Issuer:      "https://huudis.com",
		ClientID:    "oc_x",
		AccessToken: "sess_at_1",
		ExpiresAt:   time.Now().Unix() + 3600,
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.Write(envelopeWrap(map[string]any{"status": "ok"}))
	}))
	defer srv.Close()
	c := NewClient(ClientOptions{BaseURL: srv.URL, Session: sess})

	if _, err := c.Account.Me(context.Background(), ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "Bearer sess_at_1" {
		t.Fatalf("session bearer not injected: %q", got)
	}
}

// ─── Health (no auth) ─────────────────────────────────────────────────

func TestHealthRoute(t *testing.T) {
	var path, auth string
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		w.Write(envelopeWrap(map[string]any{"status": "ok"}))
	}, "")
	defer srv.Close()

	h, err := c.Health(context.Background())
	if err != nil {
		t.Fatalf("health failed: %v", err)
	}
	if path != "/api/v1/health" {
		t.Fatalf("path = %q, want /api/v1/health", path)
	}
	if auth != "" {
		t.Fatalf("health should not send auth header, got %q", auth)
	}
	if h.Status != "ok" {
		t.Fatalf("status = %q, want ok", h.Status)
	}
}

// ─── Links ────────────────────────────────────────────────────────────

func TestLinksList_PagedShape(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/links" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("tag") != "promo" || r.URL.Query().Get("limit") != "10" {
			t.Fatalf("query = %v", r.URL.Query())
		}
		w.Write(envelopeWrap(map[string]any{
			"items":      []map[string]any{{"id": "lnk_1", "slug": "a", "url": "https://e", "workspaceId": "ws_1", "createdAt": "t", "updatedAt": "t"}},
			"nextCursor": "cur_2",
		}))
	}, "k")
	defer srv.Close()

	page, err := c.Links.List(context.Background(), LinksListQuery{Tag: "promo", Limit: 10}, "")
	if err != nil {
		t.Fatalf("list err: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "lnk_1" {
		t.Fatalf("items wrong: %+v", page.Items)
	}
	if page.NextCursor != "cur_2" {
		t.Fatalf("nextCursor = %q", page.NextCursor)
	}
}

func TestLinksList_BareArray(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write(envelopeWrap([]map[string]any{
			{"id": "lnk_a", "slug": "a", "url": "https://e", "workspaceId": "w", "createdAt": "t", "updatedAt": "t"},
			{"id": "lnk_b", "slug": "b", "url": "https://e", "workspaceId": "w", "createdAt": "t", "updatedAt": "t"},
		}))
	}, "k")
	defer srv.Close()

	page, err := c.Links.List(context.Background(), LinksListQuery{}, "")
	if err != nil {
		t.Fatalf("list err: %v", err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(page.Items))
	}
}

func TestLinksCreate_RoundTrip(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/links" {
			t.Fatalf("method=%s path=%s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		if in["url"] != "https://forjio.com" {
			t.Fatalf("body url = %v", in["url"])
		}
		w.Write(envelopeWrap(map[string]any{
			"id": "lnk_new", "slug": "abc", "url": in["url"], "workspaceId": "ws", "createdAt": "t", "updatedAt": "t",
		}))
	}, "k")
	defer srv.Close()

	link, err := c.Links.Create(context.Background(), LinksCreateInput{URL: "https://forjio.com"}, "")
	if err != nil {
		t.Fatalf("create err: %v", err)
	}
	if link.ID != "lnk_new" || link.Slug != "abc" {
		t.Fatalf("link = %+v", link)
	}
}

func TestLinksBulk_RoundTrip(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/links/bulk" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"action":"archive"`) {
			t.Fatalf("body missing action: %s", body)
		}
		w.Write(envelopeWrap(map[string]any{"affected": 3}))
	}, "k")
	defer srv.Close()

	res, err := c.Links.Bulk(context.Background(), "archive", []string{"a", "b", "c"}, "")
	if err != nil {
		t.Fatalf("bulk err: %v", err)
	}
	if res.Affected != 3 {
		t.Fatalf("affected = %d", res.Affected)
	}
}

// ─── Stats ────────────────────────────────────────────────────────────

func TestStatsShow_QueryParams(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/links/lnk_1/stats" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("from") != "2026-01-01" || r.URL.Query().Get("to") != "2026-02-01" {
			t.Fatalf("query = %v", r.URL.Query())
		}
		w.Write(envelopeWrap(map[string]any{"totalClicks": 42, "uniqueVisitors": 30}))
	}, "k")
	defer srv.Close()

	stats, err := c.Stats.Show(context.Background(), "lnk_1", StatsShowQuery{From: "2026-01-01", To: "2026-02-01"}, "")
	if err != nil {
		t.Fatalf("show err: %v", err)
	}
	if stats.TotalClicks != 42 {
		t.Fatalf("totalClicks = %d", stats.TotalClicks)
	}
}

// ─── QR ───────────────────────────────────────────────────────────────

func TestQRCreate_RoundTrip(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/qr-codes" || r.Method != "POST" {
			t.Fatalf("method=%s path=%s", r.Method, r.URL.Path)
		}
		w.Write(envelopeWrap(map[string]any{
			"id": "qr_1", "url": "https://e", "imageUrl": "https://img", "createdAt": "t",
		}))
	}, "k")
	defer srv.Close()

	qr, err := c.QR.Create(context.Background(), QRCreateInput{URL: "https://e", Label: "promo"}, "")
	if err != nil {
		t.Fatalf("qr create err: %v", err)
	}
	if qr.ID != "qr_1" {
		t.Fatalf("qr = %+v", qr)
	}
}

// ─── Tags ─────────────────────────────────────────────────────────────

func TestTagsList(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/tags" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		w.Write(envelopeWrap([]map[string]any{{"name": "promo", "linkCount": 5}}))
	}, "k")
	defer srv.Close()

	tags, err := c.Tags.List(context.Background(), "")
	if err != nil {
		t.Fatalf("tags list err: %v", err)
	}
	if len(tags) != 1 || tags[0].Name != "promo" || tags[0].LinkCount != 5 {
		t.Fatalf("tags = %+v", tags)
	}
}

// ─── Domains ──────────────────────────────────────────────────────────

func TestDomainsAddAndVerify(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/domains":
			w.Write(envelopeWrap(map[string]any{
				"id": "dom_1", "domain": "ex.com", "status": "pending", "createdAt": "t",
			}))
		case "/api/v1/domains/dom_1/verify":
			w.Write(envelopeWrap(map[string]any{
				"id": "dom_1", "domain": "ex.com", "status": "verified", "createdAt": "t",
			}))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}, "k")
	defer srv.Close()

	d, err := c.Domains.Add(context.Background(), "ex.com", "")
	if err != nil {
		t.Fatalf("add err: %v", err)
	}
	if d.Status != "pending" {
		t.Fatalf("status = %s", d.Status)
	}
	v, err := c.Domains.Verify(context.Background(), "dom_1", "")
	if err != nil {
		t.Fatalf("verify err: %v", err)
	}
	if v.Status != "verified" {
		t.Fatalf("post-verify status = %s", v.Status)
	}
}

// ─── Billing ──────────────────────────────────────────────────────────

func TestBillingCheckoutAndUsage(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/billing/checkout":
			w.Write(envelopeWrap(map[string]any{"checkoutUrl": "https://pay.example/123"}))
		case "/api/v1/billing/usage":
			w.Write(envelopeWrap(map[string]any{
				"linksCreated": 12, "monthlyClickLimit": 5000,
				"monthlyClicksUsed": 1200, "asOf": "2026-05-12",
			}))
		default:
			t.Fatalf("unexpected: %s", r.URL.Path)
		}
	}, "k")
	defer srv.Close()

	co, err := c.Billing.Checkout(context.Background(), "plan_pro", "")
	if err != nil {
		t.Fatalf("checkout err: %v", err)
	}
	if co.CheckoutURL != "https://pay.example/123" {
		t.Fatalf("url = %s", co.CheckoutURL)
	}
	u, err := c.Billing.Usage(context.Background(), "")
	if err != nil {
		t.Fatalf("usage err: %v", err)
	}
	if u.LinksCreated != 12 || u.MonthlyClicksUsed != 1200 {
		t.Fatalf("usage = %+v", u)
	}
}

// ─── Workspace + members ──────────────────────────────────────────────

func TestWorkspaceShowAndMembersAdd(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/workspaces/current":
			w.Write(envelopeWrap(map[string]any{
				"id": "ws_1", "name": "My WS", "plan": "pro", "createdAt": "t",
			}))
		case "/api/v1/workspaces/current/members":
			if r.Method != "POST" {
				t.Fatalf("expected POST, got %s", r.Method)
			}
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"email":"new@x.com"`) {
				t.Fatalf("body missing email: %s", body)
			}
			w.Write(envelopeWrap(map[string]any{"id": "m_1", "email": "new@x.com", "role": "editor"}))
		default:
			t.Fatalf("unexpected: %s", r.URL.Path)
		}
	}, "k")
	defer srv.Close()

	ws, err := c.Workspace.Show(context.Background(), "")
	if err != nil {
		t.Fatalf("show err: %v", err)
	}
	if ws.Name != "My WS" {
		t.Fatalf("name = %s", ws.Name)
	}
	m, err := c.Workspace.Members.Add(context.Background(), "new@x.com", "editor", "")
	if err != nil {
		t.Fatalf("members add err: %v", err)
	}
	if m["email"] != "new@x.com" {
		t.Fatalf("member = %+v", m)
	}
}

// ─── API keys + account ───────────────────────────────────────────────

func TestAPIKeysCreate(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/api-keys" || r.Method != "POST" {
			t.Fatalf("method=%s path=%s", r.Method, r.URL.Path)
		}
		w.Write(envelopeWrap(map[string]any{
			"id": "ak_1", "name": "ci", "prefix": "lk_", "secret": "lk_full_secret_once", "createdAt": "t",
		}))
	}, "k")
	defer srv.Close()
	k, err := c.APIKeys.Create(context.Background(), "ci", "")
	if err != nil {
		t.Fatalf("create err: %v", err)
	}
	if k.Secret != "lk_full_secret_once" {
		t.Fatalf("secret = %s", k.Secret)
	}
}

func TestAccountChangePassword(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/change-password" || r.Method != "POST" {
			t.Fatalf("method=%s path=%s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"currentPassword":"old"`) ||
			!strings.Contains(string(body), `"newPassword":"new"`) {
			t.Fatalf("body = %s", body)
		}
		w.Write(envelopeWrap(nil))
	}, "k")
	defer srv.Close()

	if err := c.Account.ChangePassword(context.Background(), "old", "new", ""); err != nil {
		t.Fatalf("change password err: %v", err)
	}
}

// ─── Error envelope ───────────────────────────────────────────────────

func TestEnvelopeErrorSurfacesAsError(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write(envelopeErrorJSON("INVALID_INPUT", "url is required"))
	}, "k")
	defer srv.Close()

	_, err := c.Links.Create(context.Background(), LinksCreateInput{}, "")
	if err == nil {
		t.Fatal("expected error")
	}
	e, ok := err.(*Error)
	if !ok {
		t.Fatalf("err type = %T, want *Error", err)
	}
	if e.Code != "INVALID_INPUT" {
		t.Fatalf("code = %q", e.Code)
	}
	if e.Status != http.StatusBadRequest {
		t.Fatalf("status = %d", e.Status)
	}
	if e.RequestID != "req_test_err" {
		t.Fatalf("requestId = %q", e.RequestID)
	}
}

// ─── 401 → refresh → retry ────────────────────────────────────────────

func TestUnauthorized_TriggersRefreshAndRetry(t *testing.T) {
	var attempts int
	// Mock OIDC discovery + token endpoint on a single server.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]any{
				"issuer":                        "ISSUER_PLACEHOLDER",
				"device_authorization_endpoint": "ISSUER_PLACEHOLDER/device",
				"token_endpoint":                "ISSUER_PLACEHOLDER/token",
				"jwks_uri":                      "ISSUER_PLACEHOLDER/jwks",
			})
		case "/token":
			json.NewEncoder(w).Encode(map[string]any{
				"access_token": "refreshed_at_99", "expires_in": 3600, "token_type": "Bearer", "refresh_token": "rt_new",
			})
		case "/api/v1/auth/me":
			attempts++
			if attempts == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				w.Write(envelopeErrorJSON("UNAUTHENTICATED", "token expired"))
				return
			}
			if r.Header.Get("Authorization") != "Bearer refreshed_at_99" {
				t.Fatalf("post-refresh auth header = %q", r.Header.Get("Authorization"))
			}
			w.Write(envelopeWrap(map[string]any{"email": "a@b.com"}))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	// Patch the discovery JSON to point at our server. We have to
	// re-write the response after we know srv.URL; simplest path is to
	// seed the discovery cache directly.
	ClearDiscoveryCache()
	discoveryMu.Lock()
	discoveryCache[srv.URL] = &DiscoveryDocument{
		Issuer:                      srv.URL,
		DeviceAuthorizationEndpoint: srv.URL + "/device",
		TokenEndpoint:               srv.URL + "/token",
		JWKSURI:                     srv.URL + "/jwks",
	}
	discoveryMu.Unlock()

	sess := NewSession(SessionOptions{
		Issuer: srv.URL, ClientID: "oc_x",
		AccessToken:  "stale_at",
		RefreshToken: "rt_old",
		ExpiresAt:    time.Now().Unix() + 3600, // not expired yet, so proactive refresh won't fire
	})
	c := NewClient(ClientOptions{BaseURL: srv.URL, Session: sess})

	out, err := c.Account.Me(context.Background(), "")
	if err != nil {
		t.Fatalf("expected reactive refresh to recover, got: %v", err)
	}
	if out["email"] != "a@b.com" {
		t.Fatalf("payload = %+v", out)
	}
	if attempts != 2 {
		t.Fatalf("expected 2 attempts (initial + post-refresh), got %d", attempts)
	}
	if sess.AccessToken() != "refreshed_at_99" {
		t.Fatalf("session not updated: %q", sess.AccessToken())
	}
}

// ─── stripBearer helper ───────────────────────────────────────────────

func TestStripBearer(t *testing.T) {
	cases := map[string]string{
		"Bearer abc":   "abc",
		"bearer  xyz ": "xyz",
		"plain":        "plain",
		"":             "",
	}
	for in, want := range cases {
		if got := stripBearer(in); got != want {
			t.Errorf("stripBearer(%q) = %q, want %q", in, got, want)
		}
	}
}

// The server reads `plan` for a checkout and answers with the hosted checkout's URL.
func TestBillingCheckoutSendsPlan(t *testing.T) {
	var body map[string]any
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Write(envelopeWrap(map[string]any{"checkoutUrl": "https://plugipay.com/c/cs_1", "sessionId": "cs_1"}))
	}, "lsk_live_abc")
	defer srv.Close()
	out, err := c.Billing.Checkout(context.Background(), "PRO", "")
	if err != nil {
		t.Fatal(err)
	}
	if body["plan"] != "PRO" || out.CheckoutURL != "https://plugipay.com/c/cs_1" || out.SessionID != "cs_1" {
		t.Fatalf("sent %v, got %+v", body, out)
	}
}
