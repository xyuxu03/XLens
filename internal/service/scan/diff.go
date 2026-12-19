package scan

import (
	"context"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// ScanDiff is the new-asset diff of a scan (M11): assets first observed at or
// after the scan started — i.e. what this run newly discovered (the value of a
// recurring schedule / re-scan).
//
// Total is the authoritative aggregate count for the scope; Included is how
// many detail rows this response carries (bounded by the report/list preview
// cap); Truncated reports Total > Included. ByType is aggregated in the
// database, never by counting the bounded detail page.
type ScanDiff struct {
	ScanID    string         `json:"scan_id"`
	Since     time.Time      `json:"since"`
	Total     int            `json:"total"`
	Included  int            `json:"included"`
	Truncated bool           `json:"truncated"`
	ByType    map[string]int `json:"by_type"`
	Assets    []*asset.Asset `json:"assets"`
}

// AssetValues returns "type value" strings (agent-friendly compact form).
func (d *ScanDiff) AssetValues() []string {
	out := make([]string, 0, len(d.Assets))
	for _, a := range d.Assets {
		out = append(out, string(a.Type)+" "+a.Value)
	}
	return out
}

// diffDetailLimit caps the detail rows the legacy diff/report preview carries;
// the aggregate total and by_type cover the full scope.
const diffDetailLimit = 1000

// Diff computes the new assets of a scan against the project's prior state.
// The category totals come from the same aggregate query as Summary; only the
// first diffDetailLimit detail rows are materialized.
func (s *ScanService) Diff(ctx context.Context, ref string) (*ScanDiff, error) {
	sc, err := s.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	since := sc.CreatedAt
	if sc.StartedAt != nil {
		since = *sc.StartedAt
	}
	q := asset.AssetQuery{ProjectID: sc.ProjectID, ScanID: sc.ID, Since: &since}
	total, err := s.queries.CountAssets(ctx, q)
	if err != nil {
		return nil, err
	}
	byTypeRaw, err := contract.CountAssetsByTypeQuery(ctx, s.queries, q)
	if err != nil {
		return nil, err
	}
	byType := make(map[string]int, len(byTypeRaw))
	for t, n := range byTypeRaw {
		byType[string(t)] = n
	}
	q.Limit, q.Offset = diffDetailLimit, 0
	list, err := s.queries.ListAssets(ctx, q)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []*asset.Asset{}
	}
	return &ScanDiff{
		ScanID:    sc.ID,
		Since:     since,
		Total:     total,
		Included:  len(list),
		Truncated: total > len(list),
		ByType:    byType,
		Assets:    list,
	}, nil
}

// ScanDiffPage is the paged diff view. It keeps the aggregate totals and
// per-type counts for the whole scope, then returns one page of detail rows.
// total is the row count for the requested type filter; scope_total is the
// count across every type (the "全部" tab); by_type carries the per-type
// counts for the same since/scan/project scope.
type ScanDiffPage struct {
	ScanID     string         `json:"scan_id"`
	Since      time.Time      `json:"since"`
	AssetType  string         `json:"asset_type,omitempty"`
	Total      int            `json:"total"`
	ScopeTotal int            `json:"scope_total"`
	ByType     map[string]int `json:"by_type"`
	Assets     []*asset.Asset `json:"assets"`
	Offset     int            `json:"offset"`
	Limit      int            `json:"limit"`
	Included   int            `json:"included"`
	HasMore    bool           `json:"has_more"`
	Truncated  bool           `json:"truncated"`
}

// DiffPage returns the paged diff view: the same since/scan/project scope as
// Diff, aggregate per-type totals computed by the database, and one page of
// detail rows (optionally filtered by asset type).
func (s *ScanService) DiffPage(ctx context.Context, ref, assetType string, limit, offset int) (*ScanDiffPage, error) {
	sc, err := s.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	since := sc.CreatedAt
	if sc.StartedAt != nil {
		since = *sc.StartedAt
	}
	base := asset.AssetQuery{ProjectID: sc.ProjectID, ScanID: sc.ID, Since: &since}
	byTypeRaw, err := contract.CountAssetsByTypeQuery(ctx, s.queries, base)
	if err != nil {
		return nil, err
	}
	byType := make(map[string]int, len(byTypeRaw))
	scopeTotal := 0
	for t, n := range byTypeRaw {
		byType[string(t)] = n
		scopeTotal += n
	}
	q := base
	if assetType != "" {
		if !asset.Type(assetType).Valid() {
			return nil, contract.Invalid("unknown asset type " + assetType)
		}
		q.Types = []asset.Type{asset.Type(assetType)}
	}
	total, err := s.queries.CountAssets(ctx, q)
	if err != nil {
		return nil, err
	}
	q.Limit, q.Offset = limit, offset
	assets, err := s.queries.ListAssets(ctx, q)
	if err != nil {
		return nil, err
	}
	if assets == nil {
		assets = []*asset.Asset{}
	}
	included := len(assets)
	hasMore := offset+included < total
	return &ScanDiffPage{
		ScanID:     sc.ID,
		Since:      since,
		AssetType:  assetType,
		Total:      total,
		ScopeTotal: scopeTotal,
		ByType:     byType,
		Assets:     assets,
		Offset:     offset,
		Limit:      limit,
		Included:   included,
		HasMore:    hasMore,
		Truncated:  hasMore,
	}, nil
}
