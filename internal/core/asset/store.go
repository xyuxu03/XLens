package asset

import (
	"context"
	"net/url"
	"time"
)

func urlHost(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", false
	}
	return u.Hostname(), true
}

type Store interface {
	UpsertAsset(ctx context.Context, a *Asset) error
	UpsertEdge(ctx context.Context, e *Edge) error
}

// ContentStore persists content-addressed evidence bodies (the shared
// page-watch content_blob table). Optional: a merger that receives a
// content-bearing finding from a store without this support fails that
// finding — evidence must never be silently dropped after the asset is
// already written.
type ContentStore interface {
	PutContentBlob(ctx context.Context, hash, contentType string, body []byte) error
}

type ProjectStore interface {
	CreateProject(ctx context.Context, p *Project) error
	GetProject(ctx context.Context, id string) (*Project, error)
	// GetProjectBySeq resolves the public integer ID (dual addressing).
	GetProjectBySeq(ctx context.Context, seq int) (*Project, error)
	UpdateProjectScope(ctx context.Context, id string, domains, cidrs []string) error
	UpdateProjectEgress(ctx context.Context, id string, egress map[string]any) error
	// UpdateProjectConfig replaces the project's free-form config blob (auth
	// material and future per-project settings).
	UpdateProjectConfig(ctx context.Context, id string, config map[string]any) error
	ListProjects(ctx context.Context) ([]*Project, error)
	// DeleteProject removes the project and everything owned by it
	// (assets, edges, endpoints, scans and their records, schedules —
	// FK cascade). Callers guard against active scans first.
	DeleteProject(ctx context.Context, id string) error
}

type QueryStore interface {
	GetAsset(ctx context.Context, id string) (*Asset, error)
	ListAssets(ctx context.Context, q AssetQuery) ([]*Asset, error)
	// CountAssets returns the total for the same query (pagination
	// envelope, M5.1 agent surface).
	CountAssets(ctx context.Context, q AssetQuery) (int, error)
	// CountAssetsByType returns per-type totals (the asset overview cards).
	CountAssetsByType(ctx context.Context, projectID string) (map[Type]int, error)
	ListAssetEdges(ctx context.Context, assetID string) ([]*Edge, []*Asset, error)
	// UpdateAssetTags applies tag additions/removals and returns the asset.
	UpdateAssetTags(ctx context.Context, id string, add, remove []string) (*Asset, error)
	// DeleteAssets removes assets (and their edges) by id; returns the count.
	DeleteAssets(ctx context.Context, ids []string) (int, error)
}

// attrFilterKeys is the public allow-list for JSON attribute filtering. It
// keeps the stored JSON attribute paths static while covering the ARL-style
// field filters.
var attrFilterKeys = map[string]struct{}{
	"title": {}, "server": {}, "webserver": {}, "ip": {}, "ips": {},
	"cname": {}, "record_type": {}, "method": {}, "template_id": {},
	"cve": {}, "kind": {}, "from": {}, "host": {}, "path": {},
	"param": {}, "params": {}, "technology": {}, "technologies": {},
	"favicon": {}, "mmh3": {}, "issuer": {}, "subject": {}, "san": {},
	"sha1": {}, "sha256": {}, "os": {}, "name": {}, "matched_url": {},
}

func AttrFilterAllowed(key string) bool {
	_, ok := attrFilterKeys[key]
	return ok
}

type AssetQuery struct {
	ProjectID string `json:"project_id,omitempty"`
	// IDs restricts the query to an explicit selection (result-set scans).
	IDs   []string `json:"ids,omitempty"`
	Types []Type   `json:"types,omitempty"`
	Tag   string   `json:"tag,omitempty"`
	// ScanID filters assets observed by a given scan (via observation table).
	ScanID string `json:"scan_id,omitempty"`
	Search string `json:"search,omitempty"`
	Source string `json:"source,omitempty"`
	// Attrs contains case-insensitive substring filters over a fixed set of
	// JSON attribute keys (title, server, template_id, kind, from, ...).
	Attrs map[string]string `json:"attrs,omitempty"`
	// StatusCodes filters numeric HTTP status attributes.
	StatusCodes  []int `json:"status_codes,omitempty"`
	AuthRequired *bool `json:"auth_required,omitempty"`
	// Severity filters vulnerability assets by their attrs.severity field
	// (e.g. "high", "critical"). Comma-separated for multiple.
	Severity string `json:"severity,omitempty"`
	// IncludeSuppressed reveals findings covered by an enabled false-positive
	// rule. Normal queries hide them while preserving observations.
	IncludeSuppressed bool `json:"include_suppressed,omitempty"`
	// Since filters to assets first seen at or after the given time (new-asset
	// diff, M11). LastSeenSince filters the latest observation time.
	Since         *time.Time `json:"since,omitempty"`
	LastSeenSince *time.Time `json:"last_seen_since,omitempty"`
	Limit         int        `json:"-"`
	Offset        int        `json:"-"`
}
