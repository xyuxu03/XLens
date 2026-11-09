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
	q := asset.AssetQuery{ProjectID: sc.ProjectID, ScanID: sc.ID, Since: &since}
	total, err := s.queries.CountAssets(ctx, q)
	if err != nil {
		return nil, err
	}
	byType := map[string]int{}
	list := make([]*asset.Asset, 0, min(total, 1000))
	for offset := 0; offset < total; offset += 1000 {
		q.Limit, q.Offset = 1000, offset
		page, err := s.queries.ListAssets(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, a := range page {
			byType[string(a.Type)]++
			if len(list) < 1000 {
				list = append(list, a)
			}
		}
	}
	return &ScanDiff{
		ScanID: sc.ID,
		Since:  since,
		Total:  total,
		ByType: byType,
		Assets: list,
	}, nil
}
