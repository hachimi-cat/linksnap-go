package linksnap

import (
	"context"
	"encoding/json"
	"net/http"
)

// ClientOptions configures NewClient.
type ClientOptions struct {
	// BaseURL defaults to https://linksnap.forjio.com.
	BaseURL string
	// Session, when set, auto-attaches its Bearer token to every request
	// and refreshes on 401 (single-flight).
	Session *Session
	// APIKey is the fallback Bearer token used when no Session is set
	// (and no per-call AuthToken is passed). Suitable for CI / headless
	// runs.
	APIKey string
	// HTTP is the underlying http.Client. Defaults to http.DefaultClient.
	HTTP *http.Client
}

// Client is the high-level LinkSnap SDK surface. Mirrors the Node SDK's
// `LinkSnapClient`: every developer-facing endpoint lives under a typed
// resource namespace (Links, Stats, QR, Tags, Domains, Billing,
// Workspace, APIKeys, Account) plus an unauthenticated Health() call.
type Client struct {
	BaseURL string
	API     *APIClient

	Links     *LinksResource
	Stats     *StatsResource
	QR        *QRResource
	Tags      *TagsResource
	Domains   *DomainsResource
	Billing   *BillingResource
	Workspace *WorkspaceResource
	APIKeys   *APIKeysResource
	Account   *AccountResource
}

// NewClient builds a Client with sensible defaults.
func NewClient(opts ClientOptions) *Client {
	base := opts.BaseURL
	if base == "" {
		base = "https://linksnap.forjio.com"
	}
	api := NewAPIClient(APIClientOptions{
		BaseURL:      base,
		Session:      opts.Session,
		HTTP:         opts.HTTP,
		DefaultToken: opts.APIKey,
	})
	c := &Client{BaseURL: base, API: api}
	c.Links = &LinksResource{api: api}
	c.Stats = &StatsResource{api: api}
	c.QR = &QRResource{api: api}
	c.Tags = &TagsResource{api: api}
	c.Domains = &DomainsResource{api: api}
	c.Billing = &BillingResource{api: api}
	c.Workspace = &WorkspaceResource{api: api, Members: &WorkspaceMembersResource{api: api}}
	c.APIKeys = &APIKeysResource{api: api}
	c.Account = &AccountResource{api: api}
	return c
}

// HealthStatus is the shape returned by GET /api/v1/health.
type HealthStatus struct {
	Status string `json:"status"`
}

// Health calls the unauthenticated /api/v1/health endpoint.
func (c *Client) Health(ctx context.Context) (*HealthStatus, error) {
	var out HealthStatus
	if err := c.API.Get(ctx, "/api/v1/health", &out, nil); err != nil {
		return nil, err
	}
	return &out, nil
}

// ─── helpers ──────────────────────────────────────────────────────────

func tokOpts(authToken string) *RequestOptions {
	if authToken == "" {
		return nil
	}
	return &RequestOptions{AuthToken: authToken}
}

func tokAndQuery(authToken string, q map[string]any) *RequestOptions {
	o := &RequestOptions{}
	if authToken != "" {
		o.AuthToken = authToken
	}
	if len(q) > 0 {
		o.Query = q
	}
	return o
}

// ─── Links ────────────────────────────────────────────────────────────

// LinksResource is the `/api/v1/links` namespace.
type LinksResource struct{ api *APIClient }

// LinksListQuery is the optional query for LinksResource.List.
type LinksListQuery struct {
	Tag      string
	Archived *bool
	Limit    int
	Cursor   string
}

func (q LinksListQuery) toMap() map[string]any {
	m := map[string]any{}
	if q.Tag != "" {
		m["tag"] = q.Tag
	}
	if q.Archived != nil {
		m["archived"] = *q.Archived
	}
	if q.Limit > 0 {
		m["limit"] = q.Limit
	}
	if q.Cursor != "" {
		m["cursor"] = q.Cursor
	}
	return m
}

// List returns links for the current workspace. Handles both paged
// (`{items, nextCursor}`) and bare-array responses.
func (r *LinksResource) List(ctx context.Context, q LinksListQuery, authToken string) (*LinkListPage, error) {
	var raw json.RawMessage
	if err := r.api.Get(ctx, "/api/v1/links", &raw, tokAndQuery(authToken, q.toMap())); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return &LinkListPage{}, nil
	}
	// Try paged shape first.
	var paged LinkListPage
	if err := json.Unmarshal(raw, &paged); err == nil && (paged.Items != nil || paged.NextCursor != "") {
		return &paged, nil
	}
	// Bare array.
	var arr []Link
	if err := json.Unmarshal(raw, &arr); err != nil {
		return nil, newErr("INVALID_RESPONSE", err.Error())
	}
	return &LinkListPage{Items: arr}, nil
}

// Get returns a single link by id or slug.
func (r *LinksResource) Get(ctx context.Context, idOrSlug, authToken string) (*Link, error) {
	var out Link
	if err := r.api.Get(ctx, "/api/v1/links/"+idOrSlug, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// LinksCreateInput is the body for LinksResource.Create.
type LinksCreateInput struct {
	URL         string   `json:"url"`
	Slug        string   `json:"slug,omitempty"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	ExpiresAt   string   `json:"expiresAt,omitempty"`
}

// Create makes a new short link.
func (r *LinksResource) Create(ctx context.Context, in LinksCreateInput, authToken string) (*Link, error) {
	var out Link
	if err := r.api.Post(ctx, "/api/v1/links", in, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// Update patches an existing link. Pass a map of fields to mutate
// (matches the Node SDK's `Partial<…>` shape).
func (r *LinksResource) Update(ctx context.Context, idOrSlug string, patch map[string]any, authToken string) (*Link, error) {
	var out Link
	if err := r.api.Patch(ctx, "/api/v1/links/"+idOrSlug, patch, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete removes a link.
func (r *LinksResource) Delete(ctx context.Context, idOrSlug, authToken string) error {
	return r.api.Delete(ctx, "/api/v1/links/"+idOrSlug, nil, tokOpts(authToken))
}

// LinksBulkResult mirrors `{ affected: number }`.
type LinksBulkResult struct {
	Affected int `json:"affected"`
}

// Bulk runs a bulk operation. action ∈ {"delete", "archive", "tag"}.
func (r *LinksResource) Bulk(ctx context.Context, action string, ids []string, authToken string) (*LinksBulkResult, error) {
	body := map[string]any{"action": action, "ids": ids}
	var out LinksBulkResult
	if err := r.api.Post(ctx, "/api/v1/links/bulk", body, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// Export downloads all links as CSV (returned as a string).
func (r *LinksResource) Export(ctx context.Context, authToken string) (string, error) {
	var out string
	if err := r.api.Get(ctx, "/api/v1/links/export", &out, tokOpts(authToken)); err != nil {
		return "", err
	}
	return out, nil
}

// LinksImportResult mirrors `{ imported: number }`.
type LinksImportResult struct {
	Imported int `json:"imported"`
}

// Import ingests a CSV payload.
func (r *LinksResource) Import(ctx context.Context, csv, authToken string) (*LinksImportResult, error) {
	var out LinksImportResult
	if err := r.api.Post(ctx, "/api/v1/links/import", map[string]any{"csv": csv}, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// ─── Stats ────────────────────────────────────────────────────────────

// StatsResource is the click-analytics namespace.
type StatsResource struct{ api *APIClient }

// StatsShowQuery is the optional from/to range for StatsResource.Show.
type StatsShowQuery struct {
	From string
	To   string
}

func (q StatsShowQuery) toMap() map[string]any {
	m := map[string]any{}
	if q.From != "" {
		m["from"] = q.From
	}
	if q.To != "" {
		m["to"] = q.To
	}
	return m
}

// Show returns click stats for a single link.
func (r *StatsResource) Show(ctx context.Context, idOrSlug string, q StatsShowQuery, authToken string) (*ClickStats, error) {
	var out ClickStats
	if err := r.api.Get(ctx, "/api/v1/links/"+idOrSlug+"/stats", &out, tokAndQuery(authToken, q.toMap())); err != nil {
		return nil, err
	}
	return &out, nil
}

// Export downloads a per-link stats CSV.
func (r *StatsResource) Export(ctx context.Context, idOrSlug, authToken string) (string, error) {
	var out string
	if err := r.api.Get(ctx, "/api/v1/links/"+idOrSlug+"/stats/export", &out, tokOpts(authToken)); err != nil {
		return "", err
	}
	return out, nil
}

// Workspace returns aggregate stats for the active workspace.
func (r *StatsResource) Workspace(ctx context.Context, q StatsShowQuery, authToken string) (*ClickStats, error) {
	var out ClickStats
	if err := r.api.Get(ctx, "/api/v1/workspaces/current/stats", &out, tokAndQuery(authToken, q.toMap())); err != nil {
		return nil, err
	}
	return &out, nil
}

// ─── QR codes ─────────────────────────────────────────────────────────

// QRResource is the `/api/v1/qr-codes` namespace.
type QRResource struct{ api *APIClient }

// List returns every QR code in the workspace.
func (r *QRResource) List(ctx context.Context, authToken string) ([]QRCode, error) {
	var out []QRCode
	if err := r.api.Get(ctx, "/api/v1/qr-codes", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns a single QR code.
func (r *QRResource) Get(ctx context.Context, id, authToken string) (*QRCode, error) {
	var out QRCode
	if err := r.api.Get(ctx, "/api/v1/qr-codes/"+id, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// QRCreateInput is the body for QRResource.Create.
type QRCreateInput struct {
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
}

// Create generates a new QR code.
func (r *QRResource) Create(ctx context.Context, in QRCreateInput, authToken string) (*QRCode, error) {
	var out QRCode
	if err := r.api.Post(ctx, "/api/v1/qr-codes", in, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete removes a QR code.
func (r *QRResource) Delete(ctx context.Context, id, authToken string) error {
	return r.api.Delete(ctx, "/api/v1/qr-codes/"+id, nil, tokOpts(authToken))
}

// Download returns the QR code download URL (or inline payload).
func (r *QRResource) Download(ctx context.Context, id, authToken string) (string, error) {
	var out string
	if err := r.api.Get(ctx, "/api/v1/qr-codes/"+id+"/download", &out, tokOpts(authToken)); err != nil {
		return "", err
	}
	return out, nil
}

// Stats returns QR-code click stats.
func (r *QRResource) Stats(ctx context.Context, id, authToken string) (*ClickStats, error) {
	var out ClickStats
	if err := r.api.Get(ctx, "/api/v1/qr-codes/"+id+"/stats", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// ─── Tags ─────────────────────────────────────────────────────────────

// TagsResource is the `/api/v1/tags` namespace.
type TagsResource struct{ api *APIClient }

// List returns every tag in the workspace plus its link count.
func (r *TagsResource) List(ctx context.Context, authToken string) ([]Tag, error) {
	var out []Tag
	if err := r.api.Get(ctx, "/api/v1/tags", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// ─── Domains ──────────────────────────────────────────────────────────

// DomainsResource is the `/api/v1/domains` namespace.
type DomainsResource struct{ api *APIClient }

// List returns every custom domain configured on the workspace.
func (r *DomainsResource) List(ctx context.Context, authToken string) ([]Domain, error) {
	var out []Domain
	if err := r.api.Get(ctx, "/api/v1/domains", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Add attaches a custom domain.
func (r *DomainsResource) Add(ctx context.Context, domain, authToken string) (*Domain, error) {
	var out Domain
	if err := r.api.Post(ctx, "/api/v1/domains", map[string]any{"domain": domain}, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// Verify triggers DNS-verification on a pending domain.
func (r *DomainsResource) Verify(ctx context.Context, id, authToken string) (*Domain, error) {
	var out Domain
	if err := r.api.Post(ctx, "/api/v1/domains/"+id+"/verify", nil, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// Remove detaches a domain.
func (r *DomainsResource) Remove(ctx context.Context, id, authToken string) error {
	return r.api.Delete(ctx, "/api/v1/domains/"+id, nil, tokOpts(authToken))
}

// ─── Billing ──────────────────────────────────────────────────────────

// BillingResource is the `/api/v1/billing/*` namespace.
type BillingResource struct{ api *APIClient }

// Plans returns the list of plans available for sign-up.
func (r *BillingResource) Plans(ctx context.Context, authToken string) ([]BillingPlan, error) {
	var out []BillingPlan
	if err := r.api.Get(ctx, "/api/v1/billing/plans", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Plan returns the current workspace's plan.
func (r *BillingResource) Plan(ctx context.Context, authToken string) (map[string]any, error) {
	var out map[string]any
	if err := r.api.Get(ctx, "/api/v1/billing/plan", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Subscription returns the active subscription metadata.
func (r *BillingResource) Subscription(ctx context.Context, authToken string) (map[string]any, error) {
	var out map[string]any
	if err := r.api.Get(ctx, "/api/v1/billing/subscription", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Usage returns the current period's usage counters.
func (r *BillingResource) Usage(ctx context.Context, authToken string) (*BillingUsage, error) {
	var out BillingUsage
	if err := r.api.Get(ctx, "/api/v1/billing/usage", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// History returns the workspace's payment history.
func (r *BillingResource) History(ctx context.Context, authToken string) ([]map[string]any, error) {
	var out []map[string]any
	if err := r.api.Get(ctx, "/api/v1/billing/history", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// BillingInvoicesQuery is the optional query for BillingResource.Invoices.
type BillingInvoicesQuery struct {
	Limit int
}

func (q BillingInvoicesQuery) toMap() map[string]any {
	m := map[string]any{}
	if q.Limit > 0 {
		m["limit"] = q.Limit
	}
	return m
}

// Invoices returns past invoices.
func (r *BillingResource) Invoices(ctx context.Context, q BillingInvoicesQuery, authToken string) ([]map[string]any, error) {
	var out []map[string]any
	if err := r.api.Get(ctx, "/api/v1/billing/invoices", &out, tokAndQuery(authToken, q.toMap())); err != nil {
		return nil, err
	}
	return out, nil
}

// CheckoutResult is the Plugipay-hosted checkout URL.
type CheckoutResult struct {
	URL string `json:"url"`
}

// Checkout creates a hosted checkout session for a given plan.
func (r *BillingResource) Checkout(ctx context.Context, planID, authToken string) (*CheckoutResult, error) {
	var out CheckoutResult
	if err := r.api.Post(ctx, "/api/v1/billing/checkout", map[string]any{"planId": planID}, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// Cancel cancels the active subscription at period end.
func (r *BillingResource) Cancel(ctx context.Context, authToken string) (map[string]any, error) {
	var out map[string]any
	if err := r.api.Post(ctx, "/api/v1/billing/cancel", nil, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Downgrade schedules a downgrade to a cheaper plan at period end.
func (r *BillingResource) Downgrade(ctx context.Context, planID, authToken string) (map[string]any, error) {
	var out map[string]any
	if err := r.api.Post(ctx, "/api/v1/billing/downgrade", map[string]any{"planId": planID}, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// ─── Workspace ────────────────────────────────────────────────────────

// WorkspaceResource is the `/api/v1/workspaces/current` namespace.
type WorkspaceResource struct {
	api     *APIClient
	Members *WorkspaceMembersResource
}

// Show returns the current workspace.
func (r *WorkspaceResource) Show(ctx context.Context, authToken string) (*Workspace, error) {
	var out Workspace
	if err := r.api.Get(ctx, "/api/v1/workspaces/current", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// Rename updates the workspace name.
func (r *WorkspaceResource) Rename(ctx context.Context, name, authToken string) (*Workspace, error) {
	var out Workspace
	if err := r.api.Patch(ctx, "/api/v1/workspaces/current", map[string]any{"name": name}, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// WorkspaceMembersResource is the workspace members namespace.
type WorkspaceMembersResource struct{ api *APIClient }

// List returns the workspace's members.
func (r *WorkspaceMembersResource) List(ctx context.Context, authToken string) ([]map[string]any, error) {
	var out []map[string]any
	if err := r.api.Get(ctx, "/api/v1/workspaces/current/members", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Add invites an email to the workspace.
func (r *WorkspaceMembersResource) Add(ctx context.Context, email, role, authToken string) (map[string]any, error) {
	body := map[string]any{"email": email}
	if role != "" {
		body["role"] = role
	}
	var out map[string]any
	if err := r.api.Post(ctx, "/api/v1/workspaces/current/members", body, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Remove kicks a member.
func (r *WorkspaceMembersResource) Remove(ctx context.Context, memberID, authToken string) error {
	return r.api.Delete(ctx, "/api/v1/workspaces/current/members/"+memberID, nil, tokOpts(authToken))
}

// ─── API keys ─────────────────────────────────────────────────────────

// APIKeysResource is the `/api/v1/auth/api-keys` namespace.
type APIKeysResource struct{ api *APIClient }

// List returns every API key owned by the principal.
func (r *APIKeysResource) List(ctx context.Context, authToken string) ([]APIKey, error) {
	var out []APIKey
	if err := r.api.Get(ctx, "/api/v1/auth/api-keys", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Create mints a new API key. The plaintext secret is only returned once.
func (r *APIKeysResource) Create(ctx context.Context, name, authToken string) (*APIKey, error) {
	var out APIKey
	if err := r.api.Post(ctx, "/api/v1/auth/api-keys", map[string]any{"name": name}, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete revokes an API key.
func (r *APIKeysResource) Delete(ctx context.Context, id, authToken string) error {
	return r.api.Delete(ctx, "/api/v1/auth/api-keys/"+id, nil, tokOpts(authToken))
}

// ─── Account ──────────────────────────────────────────────────────────

// AccountResource is the `/api/v1/auth/*` profile namespace.
type AccountResource struct{ api *APIClient }

// Me returns the authenticated principal.
func (r *AccountResource) Me(ctx context.Context, authToken string) (map[string]any, error) {
	var out map[string]any
	if err := r.api.Get(ctx, "/api/v1/auth/me", &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// Update patches the profile.
func (r *AccountResource) Update(ctx context.Context, patch map[string]any, authToken string) (map[string]any, error) {
	var out map[string]any
	if err := r.api.Patch(ctx, "/api/v1/auth/me", patch, &out, tokOpts(authToken)); err != nil {
		return nil, err
	}
	return out, nil
}

// ChangePassword rotates the account password.
func (r *AccountResource) ChangePassword(ctx context.Context, currentPassword, newPassword, authToken string) error {
	body := map[string]any{"currentPassword": currentPassword, "newPassword": newPassword}
	return r.api.Post(ctx, "/api/v1/auth/change-password", body, nil, tokOpts(authToken))
}

// Delete permanently deletes the account.
func (r *AccountResource) Delete(ctx context.Context, authToken string) error {
	return r.api.Delete(ctx, "/api/v1/auth/account", nil, tokOpts(authToken))
}
