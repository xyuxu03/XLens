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
}

type AssetQuery struct {
	ProjectID string
	Types     []Type
	Tag       string
	// ScanID filters assets observed by a given scan (via observation table).
	ScanID string
	Search string
	// Severity filters vulnerability assets by their attrs.severity field
	// (e.g. "high", "critical"). Comma-separated for multiple.
	Severity string
	// Since filters to assets first seen at or after the given time (new-asset
	// diff, M11).
	Since  *time.Time
	Limit  int
	Offset int
}
