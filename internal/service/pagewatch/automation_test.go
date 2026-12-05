package pagewatch_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/pagewatch"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// automationFixture wires the service on a real migrated store with a fixed
// clock, plus the raw pool for scan_event assertions.
func automationFixture(t *testing.T) (*pagewatch.Service, *storage.Store, *sql.DB, context.Context, time.Time) {
	t.Helper()
	store, db := storagetest.OpenWithDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))
	svc := pagewatch.New(storage.NewPageWatchRepo(db), pagewatch.WithClock(func() time.Time { return now }))
	return svc, store, db, ctx, now
}

func seedScan(t *testing.T, store *storage.Store, ctx context.Context, scanID string, at time.Time) {
	t.Helper()
	require.NoError(t, store.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts_" + scanID, ProjectID: "p1", Name: "page watch", Origin: "inline", CreatedAt: at},
		nil,
		&model.Scan{ID: scanID, ProjectID: "p1", TargetSetID: "ts_" + scanID, Pipeline: pagewatch.PageWatchPipeline, Status: model.ScanRunning, CreatedAt: at},
		[]*model.Stage{{ID: "st_" + scanID, ScanID: scanID, Name: "page_fetch", Capability: "page_fetch", Status: model.StagePending, CreatedAt: at}},
	))
}

func changedEvents(t *testing.T, db *sql.DB, scanID string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM scan_event WHERE scan_id = $1 AND type = 'page_changed'`,
		scanID).Scan(&n))
	return n
}

// TestCreateWatchArmsImmediateRun pins the arm-on-create contract: an
// enabled watch is due immediately (its first run establishes the change
// baseline), a disabled one stays idle.
func TestCreateWatchArmsImmediateRun(t *testing.T) {
	svc, _, _, ctx, now := automationFixture(t)
	enabled, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com/a", Kind: pagewatch.KindPage,
		Enabled: true, Interval: time.Hour,
	})
	require.NoError(t, err)
	require.NotNil(t, enabled.NextRunAt)
	require.Equal(t, now, *enabled.NextRunAt, "an enabled watch is due right away")
	require.Empty(t, enabled.ActiveScanID)
	require.Empty(t, enabled.LastError)
	require.Zero(t, enabled.ConsecutiveFailures)

	// The due list finds it: the automation chain starts with the very
	// first tick after creation.
	due, err := svc.ListDueRuns(ctx, now, 100)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.Equal(t, enabled.ID, due[0].ID)

	disabled, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com/b", Kind: pagewatch.KindPage,
		Enabled: false, Interval: time.Hour,
	})
	require.NoError(t, err)
	require.Nil(t, disabled.NextRunAt, "a disabled watch never arms")
}

// TestUpdateWatchRearmsSchedule pins the re-arm semantics: toggling enabled or
// touching the schedule recomputes the next run from the watch's own clock.
func TestUpdateWatchRearmsSchedule(t *testing.T) {
	svc, _, _, ctx, now := automationFixture(t)
	w, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com/w", Enabled: true, Interval: time.Hour,
	})
	require.NoError(t, err)

	enabled := false
	updated, err := svc.UpdateWatch(ctx, "p1", w.ID, pagewatch.UpdateWatchRequest{Enabled: &enabled})
	require.NoError(t, err)
	require.False(t, updated.Enabled)
	require.Nil(t, updated.NextRunAt, "disabling disarms the watch")

	// Re-enabling: an interval watch runs one interval later.
	enabled = true
	updated, err = svc.UpdateWatch(ctx, "p1", w.ID, pagewatch.UpdateWatchRequest{Enabled: &enabled})
	require.NoError(t, err)
	require.NotNil(t, updated.NextRunAt)
	require.Equal(t, now.Add(time.Hour), *updated.NextRunAt)

	// Switching to a cron schedule recomputes from the cron expression (the
	// interval clears in the same request — the two are mutually exclusive).
	cron := "30 11 * * *"
	zero := time.Duration(0)
	updated, err = svc.UpdateWatch(ctx, "p1", w.ID, pagewatch.UpdateWatchRequest{Cron: &cron, Interval: &zero})
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 12, 3, 11, 30, 0, 0, time.UTC), *updated.NextRunAt)
	require.Zero(t, updated.IntervalSeconds)

	// A dead cron never arms the watch.
	dead := "99 99 * * *"
	_, err = svc.UpdateWatch(ctx, "p1", w.ID, pagewatch.UpdateWatchRequest{Cron: &dead})
	require.ErrorIs(t, err, pagewatch.ErrInvalidWatch)
}

// TestCreateWatchRejectsDeadCron pins the create-time validation: a cron
// that parses shape-wise in the transport validation but never fires is
// rejected before the row is written.
func TestCreateWatchRejectsDeadCron(t *testing.T) {
	svc, _, _, ctx, _ := automationFixture(t)
	_, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com/cron", Kind: pagewatch.KindPage,
		Enabled: true, Cron: "99 99 * * *",
	})
	require.ErrorIs(t, err, pagewatch.ErrInvalidWatch)
}

// TestRecordScanFetchResolvesWatch pins the project+URL resolution used by
// the executor's recorder: the scan target carries the watch URL through a
// different normalization layer (asset.NormalizeURL does not sort the query
// and lowercases nothing), so an exact miss falls back to the
// watch-normalized form.
func TestRecordScanFetchResolvesWatch(t *testing.T) {
	svc, store, _, ctx, now := automationFixture(t)
	// Watch URL is stored watch-normalized (scheme/host lowercased, query
	// sorted): https://example.com/watched?a=1&b=2
	w, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://Example.com/watched?b=2&a=1", Kind: pagewatch.KindPage,
		Enabled: true, Interval: time.Hour,
	})
	require.NoError(t, err)
	require.Equal(t, "https://example.com/watched?a=1&b=2", w.URL)
	seedScan(t, store, ctx, "scan_1", now)

	// The scan target arrives unsorted — the normalized fallback resolves
	// the same watch.
	res, err := svc.RecordScanFetch(ctx, "p1", "https://example.com/watched?b=2&a=1", pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("hello"), ContentType: "text/html", FetchedAt: now, ScanID: "scan_1",
	})
	require.NoError(t, err)
	require.Equal(t, w.ID, res.WatchID)
	require.True(t, res.Changed, "the first fetch of a watch is the baseline change")
	require.Equal(t, pagewatch.ChangeBoth, res.ChangeKind)

	// Not the project's URL: an explicit error, never a silent record.
	_, err = svc.RecordScanFetch(ctx, "p1", "https://example.com/other", pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("x"), ContentType: "text/html", FetchedAt: now, ScanID: "scan_1",
	})
	require.ErrorIs(t, err, pagewatch.ErrWatchNotFound)
	// ...and never another project's watch.
	_, err = svc.RecordScanFetch(ctx, "p2", w.URL, pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("x"), ContentType: "text/html", FetchedAt: now, ScanID: "scan_1",
	})
	require.ErrorIs(t, err, pagewatch.ErrWatchNotFound)
}

// TestRecordScanFetchNotifiesOnlyOnChange drives the whole record → notify
// chain on the real store: the baseline fetch records but notifies nothing;
// the next changed fetch writes exactly one page_changed event for its scan;
// a retried identical fetch is an unchanged heartbeat and notifies nothing
// again.
func TestRecordScanFetchNotifiesOnlyOnChange(t *testing.T) {
	svc, store, db, ctx, now := automationFixture(t)
	w, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com/notify", Kind: pagewatch.KindPage,
		Enabled: true, Interval: time.Hour,
	})
	require.NoError(t, err)
	seedScan(t, store, ctx, "scan_n1", now)
	seedScan(t, store, ctx, "scan_n2", now)

	fetch := func(scanID, body string, at time.Time) *pagewatch.RecordFetchResult {
		res, err := svc.RecordScanFetch(ctx, "p1", "https://example.com/notify", pagewatch.FetchResult{
			StatusCode: 200, Body: []byte(body), ContentType: "text/html", FetchedAt: at, ScanID: scanID,
		})
		require.NoError(t, err)
		return res
	}

	// Baseline: changed (first observation) but NEVER notified.
	first := fetch("scan_n1", "v1", now)
	require.True(t, first.Changed)
	require.Zero(t, changedEvents(t, db, "scan_n1"), "the baseline fetch establishes history; it is not a change notification")

	// Real change: exactly one event.
	second := fetch("scan_n2", "v2", now.Add(time.Minute))
	require.True(t, second.Changed)
	require.Equal(t, pagewatch.ChangeBody, second.ChangeKind)
	require.Equal(t, 1, changedEvents(t, db, "scan_n2"))

	// Retry of the same fetch from the same scan: unchanged heartbeat, no
	// second event for the scan that already reported.
	third := fetch("scan_n2", "v2", now.Add(2*time.Minute))
	require.False(t, third.Changed)
	require.False(t, third.Recorded)
	require.Equal(t, 1, changedEvents(t, db, "scan_n2"))
	require.Zero(t, changedEvents(t, db, "scan_n1"))

	// The observation history grows only on real records.
	count, err := svc.CountObservations(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, 2, count)
}
