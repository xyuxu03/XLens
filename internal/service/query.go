package service

import (
	"context"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// QueryService reads assets, graphs and endpoints.
type QueryService struct {
	assets    asset.QueryStore
	endpoints model.EndpointStore
}

// NewQueryService builds a QueryService.
func NewQueryService(queries asset.QueryStore, store model.Store) *QueryService {
	return &QueryService{assets: queries, endpoints: store}
}

// ListAssets lists assets of a project with optional filters.
func (s *QueryService) ListAssets(ctx context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	return s.assets.ListAssets(ctx, q)
}

// GetAsset returns one asset.
func (s *QueryService) GetAsset(ctx context.Context, id string) (*asset.Asset, error) {
	return s.assets.GetAsset(ctx, id)
}

// AssetGraph is an asset with its direct neighbors.
type AssetGraph struct {
	Asset *asset.Asset   `json:"asset"`
	Edges []*asset.Edge  `json:"edges"`
	Peers []*asset.Asset `json:"peers"`
}

// GetAssetGraph returns an asset with its edges and neighbor assets.
func (s *QueryService) GetAssetGraph(ctx context.Context, id string) (*AssetGraph, error) {
	a, err := s.assets.GetAsset(ctx, id)
	if err != nil {
		return nil, err
	}
	edges, peers, err := s.assets.ListAssetEdges(ctx, id)
	if err != nil {
		return nil, err
	}
	return &AssetGraph{Asset: a, Edges: edges, Peers: peers}, nil
}

// ListEndpoints lists discovered endpoints.
func (s *QueryService) ListEndpoints(ctx context.Context, q model.EndpointQuery) ([]*model.Endpoint, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	return s.endpoints.ListEndpoints(ctx, q)
}

// GetEndpoint returns one endpoint row.
func (s *QueryService) GetEndpoint(ctx context.Context, id string) (*model.Endpoint, error) {
	return s.endpoints.GetEndpoint(ctx, id)
}

// ListURLs returns URL assets of a project.
func (s *QueryService) ListURLs(ctx context.Context, projectID string, limit int) ([]*asset.Asset, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	return s.assets.ListAssets(ctx, asset.AssetQuery{
		ProjectID: projectID, Types: []asset.Type{asset.TypeURL}, Limit: limit,
	})
}

// ListAPIs returns authoritative endpoints (openapi / graphql sources) of a
// project — the closest thing to a "full API inventory" (architecture §9).
func (s *QueryService) ListAPIs(ctx context.Context, projectID string, limit int) ([]*model.Endpoint, error) {
	all, err := s.ListEndpoints(ctx, model.EndpointQuery{ProjectID: projectID, Limit: 1000})
	if err != nil {
		return nil, err
	}
	var out []*model.Endpoint
	for _, e := range all {
		if e.Confidence == "authoritative" {
			out = append(out, e)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// WebAppAPIs returns the endpoints belonging to one webapp origin.
func (s *QueryService) WebAppAPIs(ctx context.Context, projectID, origin string, limit int) ([]*model.Endpoint, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	all, err := s.ListEndpoints(ctx, model.EndpointQuery{ProjectID: projectID, Search: origin, Limit: 1000})
	if err != nil {
		return nil, err
	}
	var out []*model.Endpoint
	for _, e := range all {
		if strings.HasPrefix(e.URL, origin+"/") || e.URL == origin {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
