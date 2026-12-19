package scan

import (
	"context"
	"fmt"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// scanAggregateStore is the optional aggregate-read surface used by the
// scan-list header and the project management page. Keeping it optional lets
// minimal test stores keep satisfying contract.EmitStore unchanged.
type scanAggregateStore interface {
	ScanCountsByProject(ctx context.Context) (map[string]int, error)
	ScanStatusCounts(ctx context.Context, projectID string) (map[string]int, error)
}

var scanStatuses = []model.ScanStatus{
	model.ScanPending,
	model.ScanRunning,
	model.ScanPausing,
	model.ScanPaused,
	model.ScanCancelling,
	model.ScanCompleted,
	model.ScanFailed,
	model.ScanCancelled,
}

// StatusCounts returns one grouped status tally for the scan list. "all" is
// the sum over every persisted status, not only the four statuses rendered as
// tabs, so paused/cancelling scans are never silently dropped from the total.
func (s *ScanService) StatusCounts(ctx context.Context, projectID string) (map[string]int, error) {
	store, ok := s.store.(scanAggregateStore)
	if !ok {
		return nil, fmt.Errorf("scan aggregate counts are not supported by this store")
	}
	raw, err := store.ScanStatusCounts(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return normalizeStatusCounts(raw), nil
}

func normalizeStatusCounts(raw map[string]int) map[string]int {
	out := make(map[string]int, len(raw)+1)
	total := 0
	for status, count := range raw {
		out[status] = count
		total += count
	}
	for _, status := range scanStatuses {
		if _, ok := out[string(status)]; !ok {
			out[string(status)] = 0
		}
	}
	out["all"] = total
	return out
}

// CountsByProject returns one grouped task total per project. The map is
// always non-nil so a fresh installation serializes as JSON `{}`.
func (s *ScanService) CountsByProject(ctx context.Context) (map[string]int, error) {
	store, ok := s.store.(scanAggregateStore)
	if !ok {
		return nil, fmt.Errorf("scan aggregate counts are not supported by this store")
	}
	counts, err := store.ScanCountsByProject(ctx)
	if err != nil {
		return nil, err
	}
	if counts == nil {
		counts = map[string]int{}
	}
	return counts, nil
}
