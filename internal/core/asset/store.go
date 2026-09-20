package asset

import (
	"context"
	"net/url"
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
	UpdateProjectScope(ctx context.Context, id string, domains, cidrs []string) error
	UpdateProjectEgress(ctx context.Context, id string, egress map[string]any) error
	ListProjects(ctx context.Context) ([]*Project, error)
}

type QueryStore interface {
	GetAsset(ctx context.Context, id string) (*Asset, error)
	ListAssets(ctx context.Context, q AssetQuery) ([]*Asset, error)
	ListAssetEdges(ctx context.Context, assetID string) ([]*Edge, []*Asset, error)
}

type AssetQuery struct {
	ProjectID string
	Types     []Type
	Tag       string
	// ScanID filters assets observed by a given scan (via observation table).
	ScanID string
	Search string
	Limit  int
	Offset int
}
