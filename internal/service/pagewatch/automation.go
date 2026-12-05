package pagewatch

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/storage"
)

// ClaimPrefix marks an active_scan_id that is a runner claim token rather
// than a created scan id ("claim_<uuid>"). The token exists between the
// atomic claim and the scan attach; a token older than the runner's claim
// timeout means the process died between the two and the run is retried.
const ClaimPrefix = "claim_"

// ListDueRuns returns enabled, idle watches whose next_run_at is due at
// `until`. The read is not a lock — the caller must ClaimRun before acting.
func (s *Service) ListDueRuns(ctx context.Context, until time.Time, limit int) ([]*Watch, error) {
	rows, err := s.repo.ListDuePageWatches(ctx, until, limit)
	if err != nil {
		return nil, err
	}
	out := make([]*Watch, 0, len(rows))
	for _, w := range rows {
		out = append(out, toWatch(w))
	}
	return out, nil
}

// ClaimRun atomically takes a due watch for one runner pass. A disabled or
// already-active watch, or one whose next run has been advanced, is not
// claimable; concurrent claimers resolve through the row lock, and exactly
// one wins.
func (s *Service) ClaimRun(ctx context.Context, id, claimRef string, now time.Time) (bool, error) {
	return s.repo.ClaimPageWatchRun(ctx, id, claimRef, now)
}

// AttachRun swaps a claim token for the created scan id. It fails (false)
// when the active ref changed underneath — a watch deleted or completed
// while creation was in flight.
func (s *Service) AttachRun(ctx context.Context, id, claimRef, scanID string, now time.Time) (bool, error) {
	return s.repo.AttachPageWatchScan(ctx, id, claimRef, scanID, now)
}

// ListActiveRunsPage returns one keyset page of runs still attached to a
// claim/scan, ordered by ascending watch id after afterID ("" = first page).
// The runner pages to exhaustion each tick; a fixed newest-first window
// would let long-running watches (whose updated_at stops moving) rotate out
// of the window and never settle, wedging their claim forever.
func (s *Service) ListActiveRunsPage(ctx context.Context, afterID string, limit int) ([]*Watch, error) {
	rows, err := s.repo.ListActivePageWatchesAfter(ctx, afterID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]*Watch, 0, len(rows))
	for _, w := range rows {
		out = append(out, toWatch(w))
	}
	return out, nil
}

// WatchByActiveScan resolves the watch currently bound to scanID.
func (s *Service) WatchByActiveScan(ctx context.Context, scanID string) (*Watch, error) {
	w, err := s.repo.GetPageWatchByActiveScan(ctx, scanID)
	if err != nil {
		return nil, mapWatchErr(err)
	}
	return toWatch(w), nil
}

// CompleteRun releases a claim/scan and schedules the next run. An empty
// errMsg is success (the failure streak resets); a non-empty one records
// last_error and increments consecutive_failures so the runner can back the
// next run off. nextRun is nil when the watch stays idle (disabled).
func (s *Service) CompleteRun(ctx context.Context, id, activeRef, errMsg string, nextRun *time.Time, now time.Time) (bool, error) {
	return s.repo.CompletePageWatchRun(ctx, id, activeRef, errMsg, nextRun, now)
}

// RecordScanFetch records a fetch performed by a page_watch scan. The watch
// is resolved by project+URL: the scan target carries the watch URL, but the
// two layers normalize slightly differently (target rows go through
// asset.NormalizeURL, watch rows through NormalizeURL), so an exact miss
// falls back to the watch-normalized form before giving up.
func (s *Service) RecordScanFetch(ctx context.Context, projectID, url string, res FetchResult) (*RecordFetchResult, error) {
	projectID = strings.TrimSpace(projectID)
	url = strings.TrimSpace(url)
	if projectID == "" || url == "" {
		return nil, errors.New("project_id and url are required")
	}
	w, err := s.repo.GetPageWatchByURL(ctx, projectID, url)
	if errors.Is(err, storage.ErrPageWatchNotFound) {
		if normalized, nerr := NormalizeURL(url); nerr == nil && normalized != url {
			w, err = s.repo.GetPageWatchByURL(ctx, projectID, normalized)
		}
	}
	if err != nil {
		return nil, mapWatchErr(err)
	}
	return s.RecordFetch(ctx, projectID, w.ID, res)
}
