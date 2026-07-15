package linksnap

// Link mirrors the Node SDK's `Link` interface.
type Link struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	URL         string   `json:"url"`
	Title       *string  `json:"title,omitempty"`
	Description *string  `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	ExpiresAt   *string  `json:"expiresAt,omitempty"`
	Password    bool     `json:"password,omitempty"`
	WorkspaceID string   `json:"workspaceId"`
	DomainID    *string  `json:"domainId,omitempty"`
	Clicks      int      `json:"clicks,omitempty"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

// QRCode mirrors the Node SDK's `QRCode` interface.
type QRCode struct {
	ID        string  `json:"id"`
	URL       string  `json:"url"`
	Label     *string `json:"label,omitempty"`
	ImageURL  string  `json:"imageUrl"`
	Scans     int     `json:"scans,omitempty"`
	CreatedAt string  `json:"createdAt"`
}

// Tag mirrors the Node SDK's `Tag` interface.
type Tag struct {
	Name      string `json:"name"`
	LinkCount int    `json:"linkCount"`
}

// Domain mirrors the Node SDK's `Domain` interface.
// Status is one of "pending" | "verified" | "failed".
type Domain struct {
	ID        string `json:"id"`
	Domain    string `json:"domain"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
}

// Workspace mirrors the Node SDK's `Workspace` interface.
type Workspace struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Plan      string `json:"plan,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// BillingPlan mirrors the Node SDK's `BillingPlan` interface.
type BillingPlan struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Monthly  float64  `json:"monthly"`
	Features []string `json:"features"`
}

// BillingUsage mirrors the Node SDK's `BillingUsage` interface.
type BillingUsage struct {
	LinksCreated      int    `json:"linksCreated"`
	MonthlyClickLimit int    `json:"monthlyClickLimit"`
	MonthlyClicksUsed int    `json:"monthlyClicksUsed"`
	AsOf              string `json:"asOf"`
}

// APIKey mirrors the Node SDK's `ApiKey` interface. Secret only present on create.
type APIKey struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Prefix    string `json:"prefix"`
	Secret    string `json:"secret,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// ClickStats mirrors the Node SDK's `ClickStats` interface.
type ClickStats struct {
	TotalClicks    int                 `json:"totalClicks"`
	UniqueVisitors int                 `json:"uniqueVisitors"`
	ByDay          []ClickStatsByDay   `json:"byDay"`
	ByCountry      []ClickStatsCountry `json:"byCountry"`
	ByReferer      []ClickStatsReferer `json:"byReferer"`
	ByDevice       []ClickStatsDevice  `json:"byDevice"`
}

type ClickStatsByDay struct {
	Date   string `json:"date"`
	Clicks int    `json:"clicks"`
}

type ClickStatsCountry struct {
	Country string `json:"country"`
	Clicks  int    `json:"clicks"`
}

type ClickStatsReferer struct {
	Referer string `json:"referer"`
	Clicks  int    `json:"clicks"`
}

type ClickStatsDevice struct {
	Device string `json:"device"`
	Clicks int    `json:"clicks"`
}

// LinkListPage is the paginated `links.List` response shape.
// LinkSnap returns either `{items, nextCursor}` or a bare array — both
// decode into this type via the resource method.
type LinkListPage struct {
	Items      []Link `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
}
