package intel

import (
	"context"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
)

const (
	// observationDefaultLimit is used when the caller omits a page size.
	observationDefaultLimit = 500
	// observationMaxLimit bounds memory for project-wide coverage reads.
	observationMaxLimit = 2000
)

// QueryService reads assets, graphs, endpoints and observations.
type QueryService struct {
	assets       asset.QueryStore
	endpoints    model.EndpointStore
	observations model.ObservationStore
}

// NewQueryService builds a QueryService. The model.Store already exposes the
// observation timeline; no second storage abstraction is introduced.
func NewQueryService(queries asset.QueryStore, store model.Store) *QueryService {
	return &QueryService{assets: queries, endpoints: store, observations: store}
}

// ListObservations returns a bounded page of the observation timeline. A
// ProjectID scopes the read to one project (enforced in storage); Limit and
// Offset are clamped here so an agent cannot request an unbounded timeline.
func (s *QueryService) ListObservations(ctx context.Context, q model.ObservationQuery) ([]*model.Observation, error) {
	if q.Limit <= 0 {
		q.Limit = observationDefaultLimit
	}
	if q.Limit > observationMaxLimit {
		q.Limit = observationMaxLimit
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return s.observations.ListObservations(ctx, q)
}

// ListAssets lists assets of a project with optional filters.
func (s *QueryService) ListAssets(ctx context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	return s.assets.ListAssets(ctx, q)
}

// ListAssetsPage lists assets with the pagination envelope. limit defaults
// to 100 and is capped at 1000 (agent-ergonomic defaults, M5.1).
func (s *QueryService) ListAssetsPage(ctx context.Context, q asset.AssetQuery) (*contract.Page[*asset.Asset], error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	items, err := s.assets.ListAssets(ctx, q)
	if err != nil {
		return nil, err
	}
	total, err := s.assets.CountAssets(ctx, q)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*asset.Asset{} // JSON null would crash the data-table on the client (empty pages)
	}
	return &contract.Page[*asset.Asset]{Items: items, Total: total, Offset: q.Offset, Limit: q.Limit, HasMore: q.Offset+len(items) < total}, nil
}

// GetAsset returns one asset.
func (s *QueryService) GetAsset(ctx context.Context, id string) (*asset.Asset, error) {
	return s.assets.GetAsset(ctx, id)
}

// CountAssets returns the total number of assets matching the query (REST
// with_total envelope, M5.1/UI paging).
func (s *QueryService) CountAssets(ctx context.Context, q asset.AssetQuery) (int, error) {
	return s.assets.CountAssets(ctx, q)
}

// CountAssetsByTypeQuery groups a filtered asset query without changing the
// original QueryStore interface used by small embedders.
func (s *QueryService) CountAssetsByTypeQuery(ctx context.Context, q asset.AssetQuery) (map[asset.Type]int, error) {
	return contract.CountAssetsByTypeQuery(ctx, s.assets, q)
}

// CountEndpoints returns the total number of endpoints matching the query.
func (s *QueryService) CountEndpoints(ctx context.Context, q model.EndpointQuery) (int, error) {
	return s.endpoints.CountEndpoints(ctx, q)
}

// CountAssetsByType returns per-type totals (asset overview cards).
func (s *QueryService) CountAssetsByType(ctx context.Context, projectID string) (map[asset.Type]int, error) {
	return s.assets.CountAssetsByType(ctx, projectID)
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

// ListEndpointsPage lists endpoints with the pagination envelope (M5.1).
func (s *QueryService) ListEndpointsPage(ctx context.Context, q model.EndpointQuery) (*contract.Page[*model.Endpoint], error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	items, err := s.endpoints.ListEndpoints(ctx, q)
	if err != nil {
		return nil, err
	}
	total, err := s.endpoints.CountEndpoints(ctx, q)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*model.Endpoint{}
	}
	return &contract.Page[*model.Endpoint]{Items: items, Total: total, Offset: q.Offset, Limit: q.Limit, HasMore: q.Offset+len(items) < total}, nil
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
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	return s.endpoints.ListEndpoints(ctx, model.EndpointQuery{
		ProjectID:  projectID,
		Confidence: "authoritative",
		Limit:      limit,
	})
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

// UpdateAssetTags adds/removes operator tags on an asset (结果治理).
func (s *QueryService) UpdateAssetTags(ctx context.Context, id string, add, remove []string) (*asset.Asset, error) {
	return s.assets.UpdateAssetTags(ctx, id, add, remove)
}

// DeleteAssets bulk-deletes assets selected in the console.
func (s *QueryService) DeleteAssets(ctx context.Context, ids []string) (int, error) {
	return s.assets.DeleteAssets(ctx, ids)
}
