package service

import (
	"context"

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
