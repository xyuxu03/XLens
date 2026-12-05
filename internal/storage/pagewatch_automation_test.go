package storage_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// newAutomationStore opens a store plus the raw pool (event-row assertions
// read scan_event directly).
func newAutomationStore(t *testing.T) (*storage.Store, *sql.DB, *storage.PageWatchRepo, context.Context) {
	t.Helper()
	store, db := storagetest.OpenWithDB(t)
	return store, db, storage.NewPageWatchRepo(db), context.Background()
}

func seedWatch(t *testing.T, ctx context.Context, repo *storage.PageWatchRepo, id, projectID, url string, nextRun *time.Time, enabled bool) *storage.PageWatch {
	t.Helper()
	now := time.Now().UTC()
	w := &storage.PageWatch{
		ID: id, ProjectID: projectID, URL: url, Kind: storage.PageWatchKindPage,
		Enabled: enabled, Interval: time.Minute, NextRunAt: nextRun,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.CreatePageWatch(ctx, w))
	return w
}

// TestPageWatchDueListAndClaimLifecycle pins the runner's coordination
// primitives: the due list filter (enabled + idle + due), the atomic claim
// (exactly one winner, rechecked under the row lock), the attach swap and
// the run completion.
func TestPageWatchDueListAndClaimLifecycle(t *testing.T) {
	store, _, repo, ctx := newAutomationStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))

	past := now.Add(-time.Minute)
	future := now.Add(time.Hour)
	seedWatch(t, ctx, repo, "pw_due", "p1", "https://example.com/due", &past, true)
	seedWatch(t, ctx, repo, "pw_future", "p1", "https://example.com/future", &future, true)
	seedWatch(t, ctx, repo, "pw_disabled", "p1", "https://example.com/disabled", &past, false)
	seedWatch(t, ctx, repo, "pw_active", "p1", "https://example.com/active", &past, true)
	// Arm the "active" watch through the legitimate flow (claim → attach)
	// so it is excluded from the due list by its active scan.
	armed, aerr := repo.ClaimPageWatchRun(ctx, "pw_active", "claim_active", now)
	require.NoError(t, aerr)
	require.True(t, armed)
	armed, aerr = repo.AttachPageWatchScan(ctx, "pw_active", "claim_active", "scan_x", now)
	require.NoError(t, aerr)
	require.True(t, armed)

	due, err := repo.ListDuePageWatches(ctx, now, 100)
	require.NoError(t, err)
	require.Len(t, due, 1, "due, enabled and idle only")
	require.Equal(t, "pw_due", due[0].ID)

	// CLAIM 1: the atomic winner.
	claimed, err := repo.ClaimPageWatchRun(ctx, "pw_due", "claim_a", now)
	require.NoError(t, err)
	require.True(t, claimed)
	// CLAIM 2 (concurrent runner tick, second process): the active ref and
	// the due recheck under the row lock reject it.
	claimed, err = repo.ClaimPageWatchRun(ctx, "pw_due", "claim_b", now)
	require.NoError(t, err)
	require.False(t, claimed)
	// A not-due watch is never claimable.
	claimed, err = repo.ClaimPageWatchRun(ctx, "pw_future", "claim_c", now)
	require.NoError(t, err)
	require.False(t, claimed)
	// A missing watch is a hard error, not a silent noop.
	_, err = repo.ClaimPageWatchRun(ctx, "pw_missing", "claim_d", now)
	require.ErrorIs(t, err, storage.ErrPageWatchNotFound)

	// Attach swaps the token for the scan id under a compare-and-set.
	attached, err := repo.AttachPageWatchScan(ctx, "pw_due", "claim_WRONG", "scan_1", now)
	require.NoError(t, err)
	require.False(t, attached, "a stale claim ref must not overwrite the active scan")
	attached, err = repo.AttachPageWatchScan(ctx, "pw_due", "claim_a", "scan_1", now)
	require.NoError(t, err)
	require.True(t, attached)

	got, err := repo.GetPageWatchByActiveScan(ctx, "scan_1")
	require.NoError(t, err)
	require.Equal(t, "pw_due", got.ID)

	// Completion is also a compare-and-set on the active ref, and it owns
	// the failure bookkeeping.
	dueAgain := now
	ok, err := repo.CompletePageWatchRun(ctx, "pw_due", "claim_a", "", &dueAgain, now)
	require.NoError(t, err)
	require.False(t, ok, "completing with the stale claim ref must not touch the row")
	ok, err = repo.CompletePageWatchRun(ctx, "pw_due", "scan_1", "", &dueAgain, now)
	require.NoError(t, err)
	require.True(t, ok)

	got, err = repo.GetPageWatch(ctx, "p1", "pw_due")
	require.NoError(t, err)
	require.Empty(t, got.ActiveScanID)
	require.Zero(t, got.ConsecutiveFailures)
	require.Empty(t, got.LastError)
	require.NotNil(t, got.NextRunAt)

	// Arm again (the success scheduled the run for `dueAgain` — due
	// immediately) and fail through the real attached-scan path: the
	// failure streak and last_error land on the watch row.
	_, err = repo.ClaimPageWatchRun(ctx, "pw_due", "claim_e", now)
	require.NoError(t, err)
	attached, err = repo.AttachPageWatchScan(ctx, "pw_due", "claim_e", "scan_2", now)
	require.NoError(t, err)
	require.True(t, attached)
	backoff := now.Add(10 * time.Minute)
	ok, err = repo.CompletePageWatchRun(ctx, "pw_due", "scan_2", "page fetch failed: timeout", &backoff, now)
	require.NoError(t, err)
	require.True(t, ok)

	got, err = repo.GetPageWatch(ctx, "p1", "pw_due")
	require.NoError(t, err)
	require.Empty(t, got.ActiveScanID)
	require.Equal(t, 1, got.ConsecutiveFailures)
	require.Equal(t, "page fetch failed: timeout", got.LastError)
	require.NotNil(t, got.LastAttemptAt)
}

// TestPageWatchListActiveRecoversLeftovers pins the recovery read: every
// claim/scan still attached is visible (runner boot settlement + per tick).
func TestPageWatchListActiveRecoversLeftovers(t *testing.T) {
	store, _, repo, ctx := newAutomationStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))

	past := now.Add(-time.Minute)
	seedWatch(t, ctx, repo, "pw_idle", "p1", "https://example.com/idle", nil, true)
	seedWatch(t, ctx, repo, "pw_left", "p1", "https://example.com/left", &past, true)
	seedWatch(t, ctx, repo, "pw_other", "p1", "https://example.com/other", &past, true)

	require.NoError(t, store.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts1", ProjectID: "p1", Name: "n", Origin: "inline", CreatedAt: now},
		nil,
		&model.Scan{ID: "scan_left", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "page_watch", Status: model.ScanRunning, CreatedAt: now},
		[]*model.Stage{{ID: "st1", ScanID: "scan_left", Name: "page_fetch", Capability: "page_fetch", Status: model.StagePending, CreatedAt: now}},
	))
	_, err := repo.ClaimPageWatchRun(ctx, "pw_left", "claim_1", now)
	require.NoError(t, err)
	_, err = repo.ClaimPageWatchRun(ctx, "pw_other", "claim_2", now)
	require.NoError(t, err)
	_, err = repo.AttachPageWatchScan(ctx, "pw_left", "claim_1", "scan_left", now)
	require.NoError(t, err)

	active, err := repo.ListActivePageWatches(ctx, 100)
	require.NoError(t, err)
	byID := map[string]bool{}
	for _, w := range active {
		byID[w.ID] = true
	}
	require.True(t, byID["pw_left"], "a scan-attached watch is listed for settlement")
	require.True(t, byID["pw_other"], "a stuck claim token is listed for recovery")
	require.False(t, byID["pw_idle"], "an idle watch stays out of the recovery set")

	// Deleting a watch removes its recovery entry; deleting the scan while
	// the watch gone leaves no dangling row (active_scan_id is data on the
	// watch row).
	require.NoError(t, repo.DeletePageWatch(ctx, "p1", "pw_left"))
	watch, err := repo.GetPageWatchByActiveScan(ctx, "scan_left")
	require.ErrorIs(t, err, storage.ErrPageWatchNotFound)
	require.Nil(t, watch)
}

// eventRows reads the page_changed rows one fetch wrote (raw SQL: the event
// stream is the notification contract).
func eventRows(t *testing.T, db *sql.DB, scanID string) []map[string]any {
	t.Helper()
	rows, err := db.Query(`SELECT payload FROM scan_event WHERE scan_id = $1 AND type = $2 ORDER BY seq`,
		scanID, storage.PageWatchEventChanged)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var out []map[string]any
	for rows.Next() {
		var payloadRaw string
		require.NoError(t, rows.Scan(&payloadRaw))
		var payload map[string]any
		require.NoError(t, json.Unmarshal([]byte(payloadRaw), &payload))
		out = append(out, payload)
	}
	require.NoError(t, rows.Err())
	return out
}

// seedScanWatch prepares a project + a running scan + a watch bound to it:
// the minimum for a scan-driven fetch notification.
func seedScanWatch(t *testing.T, ctx context.Context, store *storage.Store, repo *storage.PageWatchRepo, projectID, scanID, watchID, url string) {
	t.Helper()
	now := time.Now().UTC()
	// The project may already exist (one project, several scans).
	if _, err := store.GetProject(ctx, projectID); err != nil {
		require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: projectID, Name: projectID, CreatedAt: now}))
	}
	require.NoError(t, store.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts_" + scanID, ProjectID: projectID, Name: "page watch", Origin: "inline", CreatedAt: now},
		nil,
		&model.Scan{ID: scanID, ProjectID: projectID, TargetSetID: "ts_" + scanID, Pipeline: "page_watch", Status: model.ScanRunning, CreatedAt: now},
		[]*model.Stage{{ID: "st_" + scanID, ScanID: scanID, Name: "page_fetch", Capability: "page_fetch", Status: model.StagePending, CreatedAt: now}},
	))
	seedWatch(t, ctx, repo, watchID, projectID, url, nil, true)
}

// recordFetch fills the PrevHash/PrevUpdatedAt serialization fields from the
// watch row's CURRENT state — exactly what the service derives before every
// write. Tests that deliberately replay a STALE decision call
// repo.RecordPageFetch directly with the old values instead.
func recordFetch(t *testing.T, ctx context.Context, repo *storage.PageWatchRepo, in storage.PageFetchInput) (*storage.PageObservation, error) {
	t.Helper()
	w, err := repo.GetPageWatch(ctx, in.ProjectID, in.WatchID)
	if err != nil {
		return nil, err
	}
	in.PrevHash = w.LastHash
	in.PrevUpdatedAt = w.UpdatedAt
	return repo.RecordPageFetch(ctx, in)
}

// TestPageWatchPageChangedEventOnce pins the notification contract:
//   - a changed, scan-driven fetch writes EXACTLY ONE page_changed event in
//     the same transaction as the observation;
//   - the payload carries watch/status/similarity/change_kind metadata and
//     NEVER page bodies;
//   - an unchanged refetch, a non-scan fetch or a NotifyChange=false fetch
//     writes nothing;
//   - the watch state moved by the first fetch means a retryed identical
//     fetch cannot double-notify.
func TestPageWatchPageChangedEventOnce(t *testing.T) {
	store, db, repo, ctx := newAutomationStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	seedScanWatch(t, ctx, store, repo, "p1", "scan_ev", "pw_ev", "https://example.com/ev")

	fetch := func(body string, scanID string, notify, wantChanged bool) {
		t.Helper()
		_, err := recordFetch(t, ctx, repo, storage.PageFetchInput{
			ProjectID: "p1", WatchID: "pw_ev", ScanID: scanID, URL: "https://example.com/ev",
			StatusCode: 200, BodyHash: asset.ContentHash([]byte(body)), Body: []byte(body),
			ContentType: "text/html; charset=utf-8", Length: int64(len(body)),
			Similarity: 0.9, ChangeKind: storage.ChangeKindBody,
			FetchedAt: now, Changed: wantChanged, RecordObservation: wantChanged, NotifyChange: notify,
		})
		require.NoError(t, err)
	}

	// First (baseline) fetch: changed, scan-driven, but the SERVICE never
	// asks a baseline to notify — with NotifyChange=false nothing is
	// written even though changed=true and a scan id is present.
	fetch("v1", "scan_ev", false, true)
	require.Empty(t, eventRows(t, db, "scan_ev"))

	// A changed fetch with NotifyChange=true: exactly one event, correct
	// metadata, no body.
	fetch("v2", "scan_ev", true, true)
	events := eventRows(t, db, "scan_ev")
	require.Len(t, events, 1)
	p := events[0]
	require.Equal(t, "pw_ev", p["watch_id"])
	require.Equal(t, "https://example.com/ev", p["url"])
	require.Equal(t, float64(200), p["status_code"])
	require.Equal(t, "body", p["change_kind"])
	require.Equal(t, asset.ContentHash([]byte("v2")), p["body_hash"])
	for k := range p {
		require.NotContains(t, []string{"body", "content", "secret"}, k, "the event payload must never carry page content")
	}

	// Retrying the SAME fetch cannot double-notify: the state the first
	// transaction wrote makes the retry an unchanged heartbeat (the DB
	// rows below simulate what the service derives).
	w, err := repo.GetPageWatch(ctx, "p1", "pw_ev")
	require.NoError(t, err)
	require.Equal(t, asset.ContentHash([]byte("v2")), w.LastHash)
	_, err = recordFetch(t, ctx, repo, storage.PageFetchInput{
		ProjectID: "p1", WatchID: "pw_ev", ScanID: "scan_ev", URL: "https://example.com/ev",
		StatusCode: 200, BodyHash: asset.ContentHash([]byte("v2")), Body: []byte("v2"),
		ContentType: "text/html; charset=utf-8", Length: 2,
		ChangeKind: storage.ChangeKindUnchanged,
		FetchedAt:  now.Add(time.Second), Changed: false, RecordObservation: false, NotifyChange: true,
	})
	require.NoError(t, err, "unchanged heartbeat with a stray notify flag still writes no event")
	require.Len(t, eventRows(t, db, "scan_ev"), 1)

	// A changed fetch with NO scan id (manual write path) never notifies.
	_, err = recordFetch(t, ctx, repo, storage.PageFetchInput{
		ProjectID: "p1", WatchID: "pw_ev", ScanID: "", URL: "https://example.com/ev",
		StatusCode: 200, BodyHash: asset.ContentHash([]byte("v3")), Body: []byte("v3"),
		ContentType: "text/html; charset=utf-8", Length: 2, ChangeKind: storage.ChangeKindBody,
		FetchedAt: now.Add(2 * time.Second), Changed: true, RecordObservation: true, NotifyChange: true,
	})
	require.NoError(t, err)
	require.Len(t, eventRows(t, db, "scan_ev"), 1)

	// A second scan's changed fetch gets its own event for its own scan_id.
	seedScanWatch(t, ctx, store, repo, "p1", "scan_ev2", "pw_ev2", "https://example.com/ev2")
	_, err = recordFetch(t, ctx, repo, storage.PageFetchInput{
		ProjectID: "p1", WatchID: "pw_ev2", ScanID: "scan_ev2", URL: "https://example.com/ev2",
		StatusCode: 200, BodyHash: asset.ContentHash([]byte("x")), Body: []byte("x"),
		ContentType: "text/html; charset=utf-8", Length: 1, ChangeKind: storage.ChangeKindBody,
		FetchedAt: now.Add(3 * time.Second), Changed: true, RecordObservation: true, NotifyChange: true,
	})
	require.NoError(t, err)
	require.Len(t, eventRows(t, db, "scan_ev2"), 1)
	require.Len(t, eventRows(t, db, "scan_ev"), 1)
}

// TestPageWatchListActivePagesThroughAll pins the settle-pass read contract:
// keyset pagination over ascending ids reaches EVERY active run exactly once,
// regardless of how many exist — a fixed newest-first page would let
// long-running (never-updated) watches rotate out of the window and never
// settle, wedging their claims forever.
func TestPageWatchListActivePagesThroughAll(t *testing.T) {
	store, _, repo, ctx := newAutomationStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))

	const total = 250
	past := now.Add(-time.Minute)
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("pw_page_%04d", i)
		seedWatch(t, ctx, repo, id, "p1", fmt.Sprintf("https://example.com/page-%04d", i), &past, true)
		claimed, err := repo.ClaimPageWatchRun(ctx, id, "claim_"+id, now)
		require.NoError(t, err)
		require.True(t, claimed)
	}

	seen := map[string]int{}
	afterID := ""
	pages := 0
	for {
		page, err := repo.ListActivePageWatchesAfter(ctx, afterID, 200)
		require.NoError(t, err)
		pages++
		for _, w := range page {
			seen[w.ID]++
		}
		if len(page) < 200 {
			break
		}
		afterID = page[len(page)-1].ID
	}
	require.Len(t, seen, total, "every active run is reachable through the keyset pages")
	for id, n := range seen {
		require.Equal(t, 1, n, "watch %s must appear on exactly one page", id)
	}
	require.Greater(t, pages, 1, "250 active runs need more than one 200-row page")
}

// TestRecordPageFetchConflictGate pins the concurrent-writer gate:
//   - a fetch whose decision was derived from watch state another writer has
//     since advanced is refused with ErrPageFetchConflict and writes NOTHING;
//   - two racing writers with the same previous state land at most one
//     observation and one page_changed event (zero events for a baseline);
//   - a stale-different-body loser never overwrites the winner's history;
//   - a status-only change replayed from the same stale decision conflicts
//     instead of duplicating the observation and the page_changed event;
//   - an ordinary retry (fresh previous state, identical body) stays
//     idempotent: heartbeat only, no second event.
func TestRecordPageFetchConflictGate(t *testing.T) {
	store, db, repo, ctx := newAutomationStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	seedScanWatch(t, ctx, store, repo, "p1", "scan_c", "pw_c", "https://example.com/c")

	prevState := func() (string, time.Time) {
		w, err := repo.GetPageWatch(ctx, "p1", "pw_c")
		require.NoError(t, err)
		return w.LastHash, w.UpdatedAt
	}
	latestBody := func() string {
		hash, body, _, ok, err := repo.GetLatestPageContent(ctx, "p1", "pw_c")
		require.NoError(t, err)
		require.True(t, ok)
		require.NotEmpty(t, hash)
		return string(body)
	}
	counts := func() (observations int, events int) {
		t.Helper()
		require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM page_observation WHERE watch_id = 'pw_c'`).Scan(&observations))
		require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scan_event WHERE scan_id = 'scan_c' AND type = $1`, storage.PageWatchEventChanged).Scan(&events))
		return observations, events
	}
	input := func(body string, status int, kind storage.ChangeKind, obs, notify bool, prevHash string, prevAt time.Time) storage.PageFetchInput {
		return storage.PageFetchInput{
			ProjectID: "p1", WatchID: "pw_c", ScanID: "scan_c", URL: "https://example.com/c",
			StatusCode: status, BodyHash: asset.ContentHash([]byte(body)), Body: []byte(body),
			ContentType: "text/html", Length: int64(len(body)), ChangeKind: kind,
			FetchedAt: now, Changed: kind != storage.ChangeKindUnchanged,
			RecordObservation: obs, NotifyChange: notify,
			PrevHash: prevHash, PrevUpdatedAt: prevAt,
		}
	}

	// --- Racing writers on an empty baseline: at most ONE observation, and
	// a baseline never notifies (0 events).
	baseHash, baseAt := prevState()
	const writers = 8
	errs := make([]error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := fmt.Sprintf("baseline-%d", i)
			_, errs[i] = repo.RecordPageFetch(ctx, input(body, 200, storage.ChangeKindBoth, true, false, baseHash, baseAt))
		}()
	}
	wg.Wait()
	baselineWins := 0
	for _, err := range errs {
		if err == nil {
			baselineWins++
		} else {
			require.ErrorIs(t, err, storage.ErrPageFetchConflict)
		}
	}
	require.Equal(t, 1, baselineWins, "exactly one baseline writer may win the row-lock race")
	obs, events := counts()
	require.Equal(t, 1, obs)
	require.Equal(t, 0, events, "a baseline fetch is not a change: no page_changed")

	// --- Racing writers on the same previous state, all changed with
	// distinct bodies: one observation, one page_changed.
	curHash, curAt := prevState()
	for i := 0; i < writers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := fmt.Sprintf("race-%d", i)
			_, _ = repo.RecordPageFetch(ctx, input(body, 200, storage.ChangeKindBody, true, true, curHash, curAt))
		}()
	}
	wg.Wait()
	obs, events = counts()
	require.Equal(t, 2, obs, "baseline + exactly one of the racing changed fetches")
	require.Equal(t, 1, events, "one changed fetch notifies exactly once")

	// --- A stale loser with a DIFFERENT body must not overwrite the
	// winner's newer history (deterministic replay of the losing branch).
	winnerHash, _ := prevState()
	_, err := repo.RecordPageFetch(ctx, input("stale-older-body", 200, storage.ChangeKindBody, true, true, curHash, curAt))
	require.ErrorIs(t, err, storage.ErrPageFetchConflict)
	w, err := repo.GetPageWatch(ctx, "p1", "pw_c")
	require.NoError(t, err)
	require.Equal(t, winnerHash, w.LastHash, "the winner's body stays the watch's latest")
	obs, events = counts()
	require.Equal(t, 2, obs)
	require.Equal(t, 1, events)

	// --- Status-only change (same body): the first writer from a fresh
	// decision records it; replaying the SAME stale decision conflicts
	// instead of writing a second observation + second page_changed event.
	freshHash, freshAt := prevState()
	_, err = repo.RecordPageFetch(ctx, input(latestBody(), 503, storage.ChangeKindStatus, true, true, freshHash, freshAt))
	require.NoError(t, err)
	obs, events = counts()
	require.Equal(t, 3, obs)
	require.Equal(t, 2, events)
	_, err = repo.RecordPageFetch(ctx, input(latestBody(), 503, storage.ChangeKindStatus, true, true, freshHash, freshAt))
	require.ErrorIs(t, err, storage.ErrPageFetchConflict, "the same stale decision must not double-record a status change")
	obs, events = counts()
	require.Equal(t, 3, obs)
	require.Equal(t, 2, events)

	// --- Ordinary retry idempotency: re-recording the current body from a
	// FRESH decision is an unchanged heartbeat — no observation, no event.
	retryHash, retryAt := prevState()
	_, err = repo.RecordPageFetch(ctx, storage.PageFetchInput{
		ProjectID: "p1", WatchID: "pw_c", ScanID: "scan_c", URL: "https://example.com/c",
		StatusCode: 503, BodyHash: retryHash, Body: []byte(latestBody()),
		ContentType: "text/html", ChangeKind: storage.ChangeKindUnchanged,
		FetchedAt: now.Add(time.Minute), Changed: false, RecordObservation: false, NotifyChange: true,
		PrevHash: retryHash, PrevUpdatedAt: retryAt,
	})
	require.NoError(t, err, "a heartbeat replaying the current body with a fresh decision is not a conflict")
	require.Len(t, eventRows(t, db, "scan_c"), 2, "a heartbeat never notifies")
	obs, _ = counts()
	require.Equal(t, 3, obs)
}

// TestPageWatchProjectDeleteCascades pins the row lifecycle: the watch and
// its observation history ride the project delete cascade.
func TestPageWatchProjectDeleteCascades(t *testing.T) {
	store, db, repo, ctx := newAutomationStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "pc", Name: "pc", CreatedAt: now}))
	seedWatch(t, ctx, repo, "pw_c", "pc", "https://cascade.example.com/", nil, true)

	_, err := recordFetch(t, ctx, repo, storage.PageFetchInput{
		ProjectID: "pc", WatchID: "pw_c", URL: "https://cascade.example.com/",
		StatusCode: 200, BodyHash: asset.ContentHash([]byte("c")), Body: []byte("c"),
		ContentType: "text/html", Length: 1, ChangeKind: storage.ChangeKindBody,
		FetchedAt: now, Changed: true, RecordObservation: true,
	})
	require.NoError(t, err)

	var obs int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM page_observation o JOIN page_watch w ON w.id = o.watch_id WHERE w.project_id = 'pc'`).Scan(&obs))
	require.Equal(t, 1, obs)

	require.NoError(t, store.DeleteProject(ctx, "pc"))
	_, err = repo.GetPageWatch(ctx, "pc", "pw_c")
	require.ErrorIs(t, err, storage.ErrPageWatchNotFound)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM page_observation o JOIN page_watch w ON w.id = o.watch_id WHERE w.project_id = 'pc'`).Scan(&obs))
	require.Zero(t, obs, "observation history dies with its watch's project")
}
