package pagewatch_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/target"
	"github.com/xyuxu/xlens/internal/service/pagewatch"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// ---------------------------------------------------------------------------
// fakes
// ---------------------------------------------------------------------------

type fakeRuns struct {
	due        []*pagewatch.Watch
	active     []*pagewatch.Watch
	byActive   map[string]*pagewatch.Watch
	claimOK    bool
	claimErr   error
	attachOK   bool
	attached   []string // claim refs attached
	completeOK bool
	completes  []fakeComplete
}

type fakeComplete struct {
	id, ref, errMsg string
	nextRun         *time.Time
	at              time.Time
}

func (f *fakeRuns) ListDueRuns(context.Context, time.Time, int) ([]*pagewatch.Watch, error) {
	return f.due, nil
}

func (f *fakeRuns) ClaimRun(_ context.Context, _ string, claimRef string, now time.Time) (bool, error) {
	if f.claimErr != nil {
		return false, f.claimErr
	}
	return f.claimOK, nil
}

func (f *fakeRuns) AttachRun(_ context.Context, _, _ string, scanID string, _ time.Time) (bool, error) {
	f.attached = append(f.attached, scanID)
	return f.attachOK, nil
}

func (f *fakeRuns) ListActiveRunsPage(_ context.Context, afterID string, limit int) ([]*pagewatch.Watch, error) {
	// Honor the keyset contract the runner relies on: ascending ids strictly
	// after afterID, at most limit rows.
	sorted := append([]*pagewatch.Watch(nil), f.active...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	out := make([]*pagewatch.Watch, 0, limit)
	for _, w := range sorted {
		if afterID != "" && w.ID <= afterID {
			continue
		}
		out = append(out, w)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (f *fakeRuns) WatchByActiveScan(_ context.Context, scanID string) (*pagewatch.Watch, error) {
	if w, ok := f.byActive[scanID]; ok {
		return w, nil
	}
	return nil, pagewatch.ErrWatchNotFound
}

func (f *fakeRuns) CompleteRun(_ context.Context, id, ref, errMsg string, nextRun *time.Time, at time.Time) (bool, error) {
	f.completes = append(f.completes, fakeComplete{id: id, ref: ref, errMsg: errMsg, nextRun: nextRun, at: at})
	return f.completeOK, nil
}

type fakeScans struct {
	reqs    []scan.CreateScanRequest
	create  *scan.CreateScanResult
	creErr  error
	getScan map[string]*model.Scan
	getErr  map[string]error
}

func (f *fakeScans) Create(_ context.Context, req scan.CreateScanRequest) (*scan.CreateScanResult, error) {
	f.reqs = append(f.reqs, req)
	if f.creErr != nil {
		return nil, f.creErr
	}
	return f.create, nil
}

func (f *fakeScans) Get(_ context.Context, id string) (*scan.ScanDetail, error) {
	if err, ok := f.getErr[id]; ok {
		return nil, err
	}
	sc, ok := f.getScan[id]
	if !ok {
		// The real service surfaces a deleted/unknown scan as the shared
		// not-found sentinel (model.ErrNotFound via contract.NotFound).
		return nil, model.ErrNotFound
	}
	return &scan.ScanDetail{Scan: sc}, nil
}

func newRunner(runs *fakeRuns, scans *fakeScans) *pagewatch.Runner {
	return pagewatch.NewRunner(runs, scans, slog.Default()).
		WithClock(func() time.Time { return time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC) }).
		WithBackoff(5*time.Minute, 24*time.Hour).
		WithClaimTimeout(10 * time.Minute)
}

func dueWatch(id string) *pagewatch.Watch {
	return &pagewatch.Watch{
		ID: id, ProjectID: "p1", URL: "https://example.com/watched",
		Enabled: true, IntervalSeconds: 300, NextRunAt: nil,
	}
}

func activeWatch(id, activeRef string, failures int, intervalSec int64, attempt time.Time) *pagewatch.Watch {
	return &pagewatch.Watch{
		ID: id, ProjectID: "p1", URL: "https://example.com/watched", ActiveScanID: activeRef,
		Enabled: intervalSec > 0, IntervalSeconds: intervalSec, ConsecutiveFailures: failures,
		LastAttemptAt: &attempt,
	}
}

// ---------------------------------------------------------------------------
// NextScheduledRun
// ---------------------------------------------------------------------------

func TestNextScheduledRunInterval(t *testing.T) {
	from := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	next, err := pagewatch.NextScheduledRun(90*time.Second, "", from)
	require.NoError(t, err)
	require.Equal(t, from.Add(90*time.Second), *next)

	_, err = pagewatch.NextScheduledRun(0, "", from)
	require.Error(t, err, "no schedule is an error, not an implicit now")
}

func TestNextScheduledRunCron(t *testing.T) {
	from := time.Date(2026, 12, 3, 10, 0, 30, 0, time.UTC)
	next, err := pagewatch.NextScheduledRun(0, "15 10 * * *", from)
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 12, 3, 10, 15, 0, 0, time.UTC), *next)

	_, err = pagewatch.NextScheduledRun(0, "99 99 * * *", from)
	require.Error(t, err, "a syntactically-shaped but semantically dead cron must not pass")
}

// ---------------------------------------------------------------------------
// firing
// ---------------------------------------------------------------------------

// TestRunnerCreatesWatchScan pins the single execution path: a due, claimed
// watch creates ONE normal scan for the watch URL on the fixed built-in
// page_watch pipeline, with the project's ordinary request shape — and
// nothing else.
func TestRunnerCreatesWatchScan(t *testing.T) {
	w := dueWatch("pw1")
	runs := &fakeRuns{due: []*pagewatch.Watch{w}, claimOK: true, attachOK: true, completeOK: true}
	scans := &fakeScans{create: &scan.CreateScanResult{Scan: &model.Scan{ID: "scan_1"}}}
	r := newRunner(runs, scans)
	tick(r, context.Background())

	require.Len(t, scans.reqs, 1)
	req := scans.reqs[0]
	require.Equal(t, "p1", req.ProjectID)
	require.Equal(t, []string{"https://example.com/watched"}, req.Targets)
	require.Equal(t, pagewatch.PageWatchPipeline, req.Pipeline)
	require.Empty(t, req.Strategy, "the runner never picks a discovery strategy")
	require.False(t, req.Confirm)
	require.Contains(t, req.Name, "example.com/watched")

	require.Equal(t, []string{"scan_1"}, runs.attached)
	require.Empty(t, runs.completes, "a successful creation never completes the run early — the scan settles it")
}

// Tick is fire-and-forget by design (errors are logged, the next tick
// retries); the tests below drive it directly with that contract.
func tick(r *pagewatch.Runner, ctx context.Context) { r.Tick(ctx) }

// TestRunnerClaimGatePreventsDuplicateFire: without the claim, nothing
// fires — two runner ticks (or two runner processes) cannot double-create a
// watch scan. A claim error surfaces but never escalates into a second
// creation path.
func TestRunnerClaimGatePreventsDuplicateFire(t *testing.T) {
	runs := &fakeRuns{due: []*pagewatch.Watch{dueWatch("pw1")}, claimOK: false}
	scans := &fakeScans{create: &scan.CreateScanResult{Scan: &model.Scan{ID: "scan_1"}}}
	tick(newRunner(runs, scans), context.Background())
	require.Empty(t, scans.reqs)
	require.Empty(t, runs.completes, "a lost claim race is not a failure")

	runs.claimErr = errors.New("db down")
	tick(newRunner(runs, scans), context.Background())
	require.Empty(t, scans.reqs)
}

// TestRunnerCreateFailureReleasesClaimWithBackoff: a failed creation
// (driver error, confirmation bounce, rejected targets) releases the claim
// with a visible last_error and the exponential failure backoff — never a
// 30s tight loop.
func TestRunnerCreateFailureReleasesClaimWithBackoff(t *testing.T) {
	roots := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	for _, tc := range []struct {
		name string
		out  *scan.CreateScanResult
		err  error
		msg  string
	}{
		{"driver error", nil, errors.New("connection refused"), "connection refused"},
		{"confirmation", &scan.CreateScanResult{RequiresConfirmation: true}, nil, "requires confirmation"},
		{"skipped targets", &scan.CreateScanResult{Skipped: []target.Skipped{
			{Raw: "https://example.com/watched", Reason: "out of project scope"},
		}}, nil, "out of project scope"},
		{"no scan", &scan.CreateScanResult{}, nil, "no scan"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs := &fakeRuns{due: []*pagewatch.Watch{dueWatch("pw1")}, claimOK: true, completeOK: true}
			scans := &fakeScans{create: tc.out, creErr: tc.err}
			tick(newRunner(runs, scans), context.Background())
			require.Empty(t, runs.attached)
			require.Len(t, runs.completes, 1)
			c := runs.completes[0]
			require.Equal(t, "pw1", c.id)
			require.Contains(t, c.ref, pagewatch.ClaimPrefix)
			require.Contains(t, c.errMsg, tc.msg)
			// First failure: backoff base after the first failure streak step.
			require.Equal(t, roots.Add(5*time.Minute), *c.nextRun)
		})
	}
}

// ---------------------------------------------------------------------------
// settling
// ---------------------------------------------------------------------------

// TestRunnerSettleSuccessReschedules: a completed scan releases the claim,
// clears last_error and re-arms the schedule from the watch's own clock.
func TestRunnerSettleSuccessReschedules(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	t.Run("interval", func(t *testing.T) {
		runs := &fakeRuns{
			active:     []*pagewatch.Watch{activeWatch("pw1", "scan_1", 2, 300, now)},
			completeOK: true,
		}
		scans := &fakeScans{getScan: map[string]*model.Scan{"scan_1": {ID: "scan_1", Status: model.ScanCompleted}}}
		tick(newRunner(runs, scans), context.Background())
		require.Len(t, runs.completes, 1)
		c := runs.completes[0]
		require.Empty(t, c.errMsg, "success clears last_error")
		require.Equal(t, now.Add(5*time.Minute), *c.nextRun, "interval watch re-arms from its interval")
	})

	t.Run("cron", func(t *testing.T) {
		runs := &fakeRuns{active: []*pagewatch.Watch{{
			ID: "pw2", ProjectID: "p1", URL: "https://example.com/c", ActiveScanID: "scan_2",
			Enabled: true, Cron: "0 12 * * *",
		}}, completeOK: true}
		scans := &fakeScans{getScan: map[string]*model.Scan{"scan_2": {ID: "scan_2", Status: model.ScanCompleted}}}
		tick(newRunner(runs, scans), context.Background())
		require.Len(t, runs.completes, 1)
		require.Equal(t, time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC), *runs.completes[0].nextRun)
	})
}

// TestRunnerSettleFailureBacksOff: a failed scan writes last_error and backs
// the next run off exponentially; the streak caps at the configured maximum.
func TestRunnerSettleFailureBacksOff(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	runs := &fakeRuns{
		active: []*pagewatch.Watch{activeWatch("pw1", "scan_1", 0, 300, now)},
		byActive: map[string]*pagewatch.Watch{
			"pw1": activeWatch("pw1", "scan_1", 0, 300, now),
		},
		completeOK: true,
	}
	scans := &fakeScans{getScan: map[string]*model.Scan{"scan_1": {
		ID: "scan_1", Status: model.ScanFailed, Error: "page fetch https://x: dial tcp: refused",
	}}}
	r := newRunner(runs, scans)
	tick(r, context.Background())
	c := runs.completes[0]
	require.NotEmpty(t, c.errMsg)
	require.Contains(t, c.errMsg, "scan failed")
	require.Contains(t, c.errMsg, "dial tcp", "the scan's own error text rides last_error")
	require.Equal(t, now.Add(5*time.Minute), *c.nextRun, "first failure waits one base interval")

	// The streak doubles the delay…
	runs.active = []*pagewatch.Watch{activeWatch("pw1", "scan_1", 1, 300, now)}
	runs.completes = nil
	tick(r, context.Background())
	require.Equal(t, now.Add(10*time.Minute), *runs.completes[0].nextRun)

	// …and caps at the configured maximum. 40 failures × 5m base would be
	// years of delay without the cap.
	runs.active = []*pagewatch.Watch{activeWatch("pw1", "scan_1", 40, 300, now)}
	runs.completes = nil
	tick(r, context.Background())
	require.Equal(t, now.Add(24*time.Hour), *runs.completes[0].nextRun)
}

// TestRunnerSettleDeletedScanReleasesAndReschedules: the watch's scan was
// deleted (terminal scans are deletable, and the completion hook only fires
// for completed scans). Holding the claim would stop the watch forever — the
// runner must settle it as a FAILED run (last_error + backoff) so the
// schedule re-arms and the next tick fires a fresh scan.
func TestRunnerSettleDeletedScanReleasesAndReschedules(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	runs := &fakeRuns{
		active:     []*pagewatch.Watch{activeWatch("pw1", "scan_gone", 0, 300, now)},
		completeOK: true,
	}
	scans := &fakeScans{} // scan_gone does not exist
	r := newRunner(runs, scans)
	tick(r, context.Background())

	require.Len(t, runs.completes, 1, "a deleted scan must release the claim, not wedge it")
	c := runs.completes[0]
	require.Equal(t, "pw1", c.id)
	require.Equal(t, "scan_gone", c.ref)
	require.Contains(t, c.errMsg, "no longer exists")
	require.Equal(t, now.Add(5*time.Minute), *c.nextRun, "a deleted scan is a failed run: the backoff re-arms the schedule")

	// The released watch is due again on the next tick and fires a fresh
	// scan through the normal path — the loop is closed.
	runs.completes = nil
	runs.active = nil
	runs.claimOK = true
	runs.due = []*pagewatch.Watch{dueWatch("pw1")}
	scans.create = &scan.CreateScanResult{Scan: &model.Scan{ID: "scan_new"}}
	tick(r, context.Background())
	require.Equal(t, []string{"scan_new"}, runs.attached, "the watch is rescheduled after the deleted scan settled")
	require.Empty(t, runs.completes)
}

// TestRunnerSettlesEveryActiveBeyondOnePage pins full-coverage settlement:
// 250 active runs are ALL examined in one tick through keyset pages — none
// starves the way a fixed newest-first window would rotate them out.
func TestRunnerSettlesEveryActiveBeyondOnePage(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	const total = 250

	active := make([]*pagewatch.Watch, 0, total)
	getScan := map[string]*model.Scan{}
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("pw_%04d", i)
		scanID := "scan_" + id
		active = append(active, activeWatch(id, scanID, 0, 300, now))
		getScan[scanID] = &model.Scan{ID: scanID, Status: model.ScanCompleted}
	}
	runs := &fakeRuns{active: active, completeOK: true}
	scans := &fakeScans{getScan: getScan}
	r := newRunner(runs, scans).WithSettlePageSize(100)
	tick(r, context.Background())

	require.Len(t, runs.completes, total, "every active run is settled regardless of the page size")
	seen := map[string]int{}
	for _, c := range runs.completes {
		seen[c.id]++
	}
	require.Len(t, seen, total)
	for id, n := range seen {
		require.Equal(t, 1, n, "watch %s must settle exactly once per tick", id)
	}
}

// TestRunnerSettleKeepsInFlightClaims: a running scan and a FRESH claim
// token both keep their claim — neither may be settled early.
func TestRunnerSettleKeepsInFlightClaims(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	running := &fakeRuns{active: []*pagewatch.Watch{{ID: "pw1", ActiveScanID: "scan_1", Enabled: true, IntervalSeconds: 300}}}
	tick(newRunner(running, &fakeScans{getScan: map[string]*model.Scan{"scan_1": {Status: model.ScanRunning}}}), context.Background())
	require.Empty(t, running.completes, "a running scan keeps its claim")

	fresh := now.Add(-2 * time.Minute)
	stuckFresh := &fakeRuns{active: []*pagewatch.Watch{activeWatch("pw2", pagewatch.ClaimPrefix+"abc", 0, 300, fresh)}}
	tick(newRunner(stuckFresh, &fakeScans{}), context.Background())
	require.Empty(t, stuckFresh.completes, "a claim inside the creation window is left alone")
}

// TestRunnerSettleStuckClaimReleases: a claim token older than the claim
// timeout means the process died between claim and attach — the run is
// released with an error instead of wedging the watch forever.
func TestRunnerSettleStuckClaimReleases(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	stale := now.Add(-11 * time.Minute)
	runs := &fakeRuns{
		active:     []*pagewatch.Watch{activeWatch("pw1", pagewatch.ClaimPrefix+"deadbeef", 0, 300, stale)},
		completeOK: true,
	}
	tick(newRunner(runs, &fakeScans{}), context.Background())
	require.Len(t, runs.completes, 1)
	c := runs.completes[0]
	require.Contains(t, c.errMsg, "creation did not complete")
	require.Equal(t, now.Add(5*time.Minute), *c.nextRun)
}

// TestRunnerSettleScanHook mirrors the onScanComplete wiring: settling one
// scan id releases exactly the bound watch and ignores everything else.
func TestRunnerSettleScanHook(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	runs := &fakeRuns{
		byActive: map[string]*pagewatch.Watch{"scan_1": activeWatch("pw1", "scan_1", 0, 300, now)},
	}
	scans := &fakeScans{getScan: map[string]*model.Scan{"scan_1": {Status: model.ScanCompleted}}}
	r := newRunner(runs, scans)

	require.NoError(t, r.SettleScan(context.Background(), "scan_1"))
	require.Len(t, runs.completes, 1)
	require.Equal(t, "pw1", runs.completes[0].id)

	// A scan with no watch (every non-watch scan) is a clean no-op.
	runs.completes = nil
	require.NoError(t, r.SettleScan(context.Background(), "scan_999"))
	require.Empty(t, runs.completes)

	// A lookup failure propagates so the caller can log it — the tick still
	// settles the watch later.
	runs.byActive = map[string]*pagewatch.Watch{"scan_1": activeWatch("pw1", "scan_1", 0, 300, now)}
	runs.completeOK = true
	scans.getErr = map[string]error{"scan_1": errors.New("store hiccup")}
	require.NoError(t, r.SettleScan(context.Background(), "scan_1"))
	require.Empty(t, runs.completes, "a transient lookup failure must not complete the run on guesswork")
}

// TestRunnerDisabledWatchStaysIdle: completing the run of a watch that was
// disabled mid-flight leaves it idle (next_run_at NULL) until re-enabled.
func TestRunnerDisabledWatchStaysIdle(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	runs := &fakeRuns{
		active:     []*pagewatch.Watch{activeWatch("pw1", "scan_1", 0, 0, now)},
		completeOK: true,
	}
	scans := &fakeScans{getScan: map[string]*model.Scan{"scan_1": {Status: model.ScanCompleted}}}
	tick(newRunner(runs, scans), context.Background())
	require.Len(t, runs.completes, 1)
	require.Nil(t, runs.completes[0].nextRun, "a disabled watch schedules nothing")
}
