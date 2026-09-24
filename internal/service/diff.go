package service

import (
	"context"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// ScanDiff is the new-asset diff of a scan (M11): assets first observed at or
// after the scan started — i.e. what this run newly discovered (the value of a
// recurring schedule / re-scan).
type ScanDiff struct {
	ScanID string         `json:"scan_id"`
	Since  time.Time      `json:"since"`
	Total  int            `json:"total"`
	ByType map[string]int `json:"by_type"`
	Assets []*asset.Asset `json:"assets"`
}

// AssetValues returns "type value" strings (agent-friendly compact form).
func (d *ScanDiff) AssetValues() []string {
	out := make([]string, 0, len(d.Assets))
	for _, a := range d.Assets {
		out = append(out, string(a.Type)+" "+a.Value)
	}
	return out
}

// Diff computes the new assets of a scan against the project's prior state.
func (s *ScanService) Diff(ctx context.Context, ref string) (*ScanDiff, error) {
	sc, err := s.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	since := sc.CreatedAt
	if sc.StartedAt != nil {
		since = *sc.StartedAt
	}
	list, err := s.queries.ListAssets(ctx, asset.AssetQuery{
		ProjectID: sc.ProjectID,
		Since:     &since,
		Limit:     5000,
	})
	if err != nil {
		return nil, err
	}
	byType := map[string]int{}
	for _, a := range list {
		byType[string(a.Type)]++
	}
	return &ScanDiff{
		ScanID: sc.ID,
		Since:  since,
		Total:  len(list),
		ByType: byType,
		Assets: list,
	}, nil
}
