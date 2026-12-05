package pagewatch_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/pagewatch"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func newFixture(t *testing.T, opts ...pagewatch.Option) (*pagewatch.Service, *sql.DB, context.Context, time.Time) {
	t.Helper()
	store, db := storagetest.OpenWithDB(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{
		ID: "p1", Name: "p1", CreatedAt: now,
	}))
	require.NoError(t, store.UpsertAsset(ctx, &asset.Asset{
		ID: "a1", ProjectID: "p1", Type: asset.TypeDomain, Value: "example.com",
		Attrs: map[string]any{}, Tags: []string{}, FirstSeen: now, LastSeen: now,
	}))
	all := append([]pagewatch.Option{pagewatch.WithClock(func() time.Time { return now })}, opts...)
	return pagewatch.New(storage.NewPageWatchRepo(db), all...), db, ctx, now
}

func createWatch(t *testing.T, svc *pagewatch.Service, ctx context.Context) *pagewatch.Watch {
	t.Helper()
	w, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1",
		URL:       "HTTPS://Example.com:443/a/../b?z=1#frag",
		Kind:      pagewatch.KindPage,
		Enabled:   true,
		Interval:  time.Minute,
	})
	require.NoError(t, err)
	return w
}

// TestWatchIntervalJsonIsSeconds pins the PUBLIC API unit contract: the
// Watch DTO's interval field is a whole number of SECONDS on the wire —
// historically it exported a Go time.Duration, whose JSON encoding is an
// integer of NANOSECONDS (3.6e12 for an hour), while create/update accepted
// seconds. The field is int64 seconds now; this test fails if anyone
// reintroduces the nanosecond leak.
func TestWatchIntervalJsonIsSeconds(t *testing.T) {
	svc, _, ctx, _ := newFixture(t)
	w := createWatch(t, svc, ctx) // one-minute interval
	require.EqualValues(t, 60, w.IntervalSeconds, "DTO field is whole seconds")

	raw, err := json.Marshal(w)
	require.NoError(t, err)
	var wire map[string]any
	require.NoError(t, json.Unmarshal(raw, &wire))
	got, ok := wire["interval_seconds"].(float64)
	require.True(t, ok, "interval_seconds must serialize as a JSON number: %s", raw)
	require.EqualValues(t, 60, got, "wire format must be seconds (60), not the %d-nanosecond Duration encoding", int64(time.Minute))
	require.NotEqual(t, float64(time.Minute), got, "nanosecond encoding on the wire would break every non-Go client")

	// Round-trip through UpdateWatch keeps the request/response units
	// consistent: the transport sends seconds, the DTO returns seconds.
	half := 90 * time.Second
	updated, err := svc.UpdateWatch(ctx, "p1", w.ID, pagewatch.UpdateWatchRequest{
		Interval: &half,
	})
	require.NoError(t, err)
	require.EqualValues(t, 90, updated.IntervalSeconds)

	// Cron-mode watches report interval_seconds = 0.
	cronWatch, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com/cron", Kind: pagewatch.KindJS,
		Cron: "0 */6 * * *",
	})
	require.NoError(t, err)
	require.Zero(t, cronWatch.IntervalSeconds)
}

func TestWatchCRUDAndProjectIsolation(t *testing.T) {
	svc, _, ctx, _ := newFixture(t)
	w := createWatch(t, svc, ctx)
	require.Equal(t, "https://example.com/b?z=1", w.URL)
	require.Equal(t, pagewatch.KindPage, w.Kind)

	_, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com/b?z=1", Kind: pagewatch.KindPage,
		Enabled: true, Interval: time.Minute,
	})
	require.ErrorIs(t, err, pagewatch.ErrWatchExists)

	got, err := svc.GetWatch(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, w.ID, got.ID)
	_, err = svc.GetWatch(ctx, "p2", w.ID)
	require.ErrorIs(t, err, pagewatch.ErrWatchNotFound)

	watches, err := svc.ListWatches(ctx, "p1", 10, 0)
	require.NoError(t, err)
	require.Len(t, watches, 1)
	watches, err = svc.ListWatches(ctx, "p2", 10, 0)
	require.NoError(t, err)
	require.Empty(t, watches)
	count, err := svc.CountWatches(ctx, "p1")
	require.NoError(t, err)
	require.Equal(t, 1, count)

	enabled := false
	updated, err := svc.UpdateWatch(ctx, "p1", w.ID, pagewatch.UpdateWatchRequest{
		URL: ptr("http://example.com/x"), Enabled: &enabled,
	})
	require.NoError(t, err)
	require.Equal(t, "http://example.com/x", updated.URL)
	require.False(t, updated.Enabled)

	_, err = svc.UpdateWatch(ctx, "p2", w.ID, pagewatch.UpdateWatchRequest{Enabled: &enabled})
	require.ErrorIs(t, err, pagewatch.ErrWatchNotFound)

	require.NoError(t, svc.DeleteWatch(ctx, "p1", w.ID))
	_, err = svc.GetWatch(ctx, "p1", w.ID)
	require.ErrorIs(t, err, pagewatch.ErrWatchNotFound)
	require.ErrorIs(t, svc.DeleteWatch(ctx, "p1", w.ID), pagewatch.ErrWatchNotFound)
}

func TestWatchValidation(t *testing.T) {
	svc, _, ctx, _ := newFixture(t)
	_, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "ftp://example.com/x", Kind: pagewatch.KindPage, Interval: time.Minute,
	})
	require.Error(t, err)
	_, err = svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com", Kind: pagewatch.KindPage,
	})
	require.Error(t, err, "interval or cron required")
	_, err = svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com", Kind: pagewatch.KindPage,
		Interval: 10 * time.Second,
	})
	require.Error(t, err, "interval lower bound")
	_, err = svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com", Kind: pagewatch.KindPage,
		Interval: time.Minute, Cron: "* * * * *",
	})
	require.Error(t, err, "mutually exclusive")
	_, err = svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com", Kind: pagewatch.KindPage,
		Cron: "bad cron",
	})
	require.Error(t, err)
	_, err = pagewatch.NormalizeURL("https://user:pass@example.com/x")
	require.Error(t, err)
}

func TestRecordFetchLifecycleAndContentDedup(t *testing.T) {
	svc, db, ctx, now := newFixture(t)
	w := createWatch(t, svc, ctx)

	first, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("hello world"), ContentType: "text/html", FetchedAt: now,
	})
	require.NoError(t, err)
	require.True(t, first.Recorded)
	require.True(t, first.Changed)
	require.Equal(t, pagewatch.ChangeBoth, first.ChangeKind)
	require.Zero(t, first.Similarity)
	require.NotNil(t, first.Observation)

	second, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("hello world"), ContentType: "text/html", FetchedAt: now.Add(time.Minute),
	})
	require.NoError(t, err)
	require.False(t, second.Recorded)
	require.False(t, second.Changed)
	require.Equal(t, pagewatch.ChangeUnchanged, second.ChangeKind)
	require.InDelta(t, 1.0, second.Similarity, 1e-9)

	third, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
		StatusCode: 201, Body: []byte("hello world"), ContentType: "text/html", FetchedAt: now.Add(2 * time.Minute),
	})
	require.NoError(t, err)
	require.True(t, third.Recorded)
	require.Equal(t, pagewatch.ChangeStatus, third.ChangeKind)
	require.InDelta(t, 1.0, third.Similarity, 1e-9)

	fourth, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
		StatusCode: 201, Body: []byte("hello brave world"), ContentType: "text/html", FetchedAt: now.Add(3 * time.Minute),
	})
	require.NoError(t, err)
	require.True(t, fourth.Recorded)
	require.Equal(t, pagewatch.ChangeBody, fourth.ChangeKind)
	require.Greater(t, fourth.Similarity, 0.0)
	require.LessOrEqual(t, fourth.Similarity, 1.0)

	fifth, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
		StatusCode: 500, Body: []byte("error page"), ContentType: "text/html", FetchedAt: now.Add(4 * time.Minute),
	})
	require.NoError(t, err)
	require.Equal(t, pagewatch.ChangeBoth, fifth.ChangeKind)

	history, err := svc.ListObservations(ctx, "p1", w.ID, 10, 0)
	require.NoError(t, err)
	require.Len(t, history, 4)
	count, err := svc.CountObservations(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, 4, count)
	_, err = svc.ListObservations(ctx, "p2", w.ID, 10, 0)
	require.NoError(t, err)

	hash, body, contentType, ok, err := svc.GetLatestContent(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "error page", body)
	require.Equal(t, "text/html", contentType)
	require.NotEmpty(t, hash)

	firstContent, err := svc.GetObservationContent(ctx, "p1", first.Observation.ID)
	require.NoError(t, err)
	require.Equal(t, "hello world", firstContent.Body)
	_, err = svc.GetObservationContent(ctx, "p2", first.Observation.ID)
	require.ErrorIs(t, err, pagewatch.ErrObservationNotFound)

	diff, err := svc.Diff(ctx, "p1", w.ID, first.Observation.ID, fourth.Observation.ID, 100)
	require.NoError(t, err)
	require.True(t, diff.Changed)
	require.False(t, diff.Truncated)
	require.Contains(t, diff.Diff, "-hello world")
	require.Contains(t, diff.Diff, "+hello brave world")

	var blobs int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM content_blob`).Scan(&blobs))
	require.Equal(t, 3, blobs, "shared unchanged/status-only bodies must be deduplicated")
}

func TestRecordUnchangedOption(t *testing.T) {
	svc, db, ctx, now := newFixture(t, pagewatch.WithRecordUnchanged(true))
	w := createWatch(t, svc, ctx)
	first, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{StatusCode: 200, Body: []byte("same"), FetchedAt: now})
	require.NoError(t, err)
	require.True(t, first.Recorded)

	second, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{StatusCode: 200, Body: []byte("same"), FetchedAt: now.Add(time.Minute)})
	require.NoError(t, err)
	require.True(t, second.Recorded)
	require.False(t, second.Changed)
	require.Equal(t, pagewatch.ChangeUnchanged, second.ChangeKind)
	var observations int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM page_observation`).Scan(&observations))
	require.Equal(t, 2, observations)

	watch, err := svc.GetWatch(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.NotNil(t, watch.LastChangedAt)
	require.True(t, watch.LastChangedAt.Equal(now))
}

func TestRecordFetchTransactionRollback(t *testing.T) {
	svc, db, ctx, now := newFixture(t)
	w := createWatch(t, svc, ctx)
	_, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("rollback"), FetchedAt: now, ScanID: "missing_scan",
	})
	require.Error(t, err)

	var blobs, observations int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM content_blob`).Scan(&blobs))
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM page_observation`).Scan(&observations))
	require.Zero(t, blobs, "content insert must roll back")
	require.Zero(t, observations)

	watch, err := svc.GetWatch(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Nil(t, watch.LastFetchedAt)
	require.Zero(t, watch.LastStatus)
}

func TestPruneObservationsAndContentBlobs(t *testing.T) {
	svc, db, ctx, now := newFixture(t)
	w := createWatch(t, svc, ctx)
	for i := 0; i < 5; i++ {
		_, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
			StatusCode: 200, Body: []byte(strings.Repeat("body-", i+1)), FetchedAt: now.Add(time.Duration(i) * time.Minute),
		})
		require.NoError(t, err)
	}
	// Blobs carry the repository's wall-clock created_at (retention prunes in
	// wall-clock terms), so backdate them onto the fixed fixture timeline for
	// deterministic assertions.
	_, err := db.ExecContext(ctx, `UPDATE content_blob SET created_at = $1`, "2025-01-01T00:00:00Z")
	require.NoError(t, err)
	count, err := svc.CountObservations(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, 5, count)

	deleted, err := svc.PruneObservationsKeep(ctx, "p1", w.ID, 2)
	require.NoError(t, err)
	require.Equal(t, int64(3), deleted)
	count, err = svc.CountObservations(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, 2, count)

	// Two observations + watch.last_hash (latest) remain referenced; the three
	// older blobs are orphaned.
	removed, err := svc.PruneContentBlobsBefore(ctx, now.Add(24*time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(3), removed)

	deleted, err = svc.PruneObservationsBefore(ctx, now.Add(24*time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(2), deleted)
	removed, err = svc.PruneContentBlobsBefore(ctx, now.Add(24*time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(1), removed, "watch.last_hash keeps the latest body")
	var blobs int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM content_blob`).Scan(&blobs))
	require.Equal(t, 1, blobs)
}

func TestLargeBodyAndUnicodeSimilarity(t *testing.T) {
	large := strings.Repeat("大页面正文 abc ", 200_000)
	require.Equal(t, 1.0, pagewatch.Similarity(large, large))
	require.GreaterOrEqual(t, pagewatch.Similarity(large, large+"x"), 0.0)
	require.LessOrEqual(t, pagewatch.Similarity(large, large+"x"), 1.0)
	require.Equal(t, 1.0, pagewatch.Similarity("", ""))
	require.Zero(t, pagewatch.Similarity("", "non-empty"))
	require.InDelta(t, 1.0, pagewatch.Similarity("你好，世界", "你好，世界"), 1e-9)
	require.GreaterOrEqual(t, pagewatch.Similarity("你好，世界", "你好，世界！"), 0.0)
	require.LessOrEqual(t, pagewatch.Similarity("你好，世界", "你好，世界！"), 1.0)
	require.NotEmpty(t, pagewatch.HashBody([]byte("你好")))

	diff, truncated := pagewatch.BoundedDiff("a\nb\nc", "a\nB\nc", 100)
	require.False(t, truncated)
	require.Contains(t, diff, "-b")
	require.Contains(t, diff, "+B")
	_, truncated = pagewatch.BoundedDiff(strings.Repeat("x\n", 10_000), "y", 10)
	require.True(t, truncated)
}

func TestRecordFetchValidation(t *testing.T) {
	svc, _, ctx, now := newFixture(t, pagewatch.WithMaxBodyBytes(4))
	w := createWatch(t, svc, ctx)
	_, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{StatusCode: 200, Body: []byte("12345"), FetchedAt: now})
	require.ErrorIs(t, err, pagewatch.ErrBodyTooLarge)
	_, err = svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{StatusCode: 600, Body: nil, FetchedAt: now})
	require.Error(t, err)
	_, err = svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{StatusCode: 200, Body: []byte{0xff}, FetchedAt: now})
	require.ErrorIs(t, err, pagewatch.ErrInvalidBodyEncoding)
	_, err = svc.RecordFetch(ctx, "p2", w.ID, pagewatch.FetchResult{StatusCode: 200, Body: nil, FetchedAt: now})
	require.ErrorIs(t, err, pagewatch.ErrWatchNotFound)
}

func TestGetContentMissing(t *testing.T) {
	svc, _, ctx, _ := newFixture(t)
	_, err := svc.GetObservationContent(ctx, "p1", 999)
	require.ErrorIs(t, err, pagewatch.ErrObservationNotFound)
}

func ptr[T any](v T) *T { return &v }

// seedRaceScan creates the real scan row the racing fetches attach their
// observation/event to (page_observation.scan_id and scan_event.scan_id both
// reference scan(id)).
func seedRaceScan(t *testing.T, db *sql.DB, scanID string) {
	t.Helper()
	store := storage.NewStore(db)
	ctx := context.Background()
	now := time.Now().UTC()
	require.NoError(t, store.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts_" + scanID, ProjectID: "p1", Name: "page watch", Origin: "inline", CreatedAt: now},
		nil,
		&model.Scan{ID: scanID, ProjectID: "p1", TargetSetID: "ts_" + scanID, Pipeline: "page_watch", Status: model.ScanRunning, CreatedAt: now},
		[]*model.Stage{{ID: "st_" + scanID, ScanID: scanID, Name: "page_fetch", Capability: "page_fetch", Status: model.StagePending, CreatedAt: now}},
	))
}

// TestRecordFetchConcurrentWriters pins the serialization contract end to
// end through the service: N goroutines race RecordFetch against one watch,
// every one of them fetching the SAME changed body (two jobs hitting one
// watch inside the same change window — the common concurrent case).
// Whatever the interleaving:
//   - no racing fetch ever fails: a writer that read the pre-winner state
//     either wins once or is a clean Conflict skip; a writer that read the
//     post-winner state derives "unchanged" and only heartbeats;
//   - at most ONE observation and ONE page_changed event land;
//   - the watch's latest body is the winner's.
//
// (Two writers with the same PREVIOUS state but different bodies are pinned
// at the repository level: TestRecordPageFetchConflictGate.)
func TestRecordFetchConcurrentWriters(t *testing.T) {
	svc, db, ctx, now := newFixture(t)
	w := createWatch(t, svc, ctx)
	seedRaceScan(t, db, "scan_race")

	// Establish the baseline: the racing fetches below all change the body
	// away from it.
	base, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("baseline"), ContentType: "text/html", FetchedAt: now,
	})
	require.NoError(t, err)
	require.True(t, base.Recorded)

	const writers = 8
	results := make([]*pagewatch.RecordFetchResult, writers)
	errs := make([]error, writers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i], errs[i] = svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
				StatusCode: 200, Body: []byte("race-body"), ContentType: "text/html",
				FetchedAt: now.Add(time.Minute), ScanID: "scan_race",
			})
		}()
	}
	close(start)
	wg.Wait()

	recorded, conflicts, heartbeats := 0, 0, 0
	for i := range errs {
		require.NoError(t, errs[i], "a losing concurrent fetch is a skip, never a job failure")
		switch {
		case results[i].Recorded:
			recorded++
		case results[i].Conflict:
			conflicts++
			require.Nil(t, results[i].Observation)
		default:
			heartbeats++ // read the post-winner state: unchanged heartbeat
			require.Nil(t, results[i].Observation)
			require.False(t, results[i].Changed)
		}
	}
	require.Equal(t, writers, recorded+conflicts+heartbeats, "every racing fetch is accounted for")
	require.GreaterOrEqual(t, recorded, 1, "the first committer always records")
	require.LessOrEqual(t, recorded, 1, "a second winner would duplicate the change")

	var observations, events int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM page_observation`).Scan(&observations))
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scan_event WHERE type = $1`, storage.PageWatchEventChanged).Scan(&events))
	require.Equal(t, 2, observations, "baseline + at most one racing writer")
	require.Equal(t, 1, events, "one changed fetch, one page_changed — never a duplicate")

	watch, err := svc.GetWatch(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, pagewatch.HashBody([]byte("race-body")), watch.LastHash, "the latest body is the winner's, never a loser's")
}

// TestRecordFetchStaleWriterDoesNotOverwrite deterministically replays the
// losing branch at the service level: a fetch whose decision was derived
// from the pre-winner state arrives after a newer fetch recorded — it must
// be skipped (no observation, no event, latest history intact), never an
// error and never an overwrite.
func TestRecordFetchStaleWriterDoesNotOverwrite(t *testing.T) {
	svc, db, ctx, now := newFixture(t)
	w := createWatch(t, svc, ctx)
	seedRaceScan(t, db, "scan_seq")

	// Baseline first: a fetch that records but never notifies.
	baseline, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("original"), ContentType: "text/html",
		FetchedAt: now, ScanID: "scan_seq",
	})
	require.NoError(t, err)
	require.True(t, baseline.Recorded)

	// Capture the pre-winner decision state: what a concurrent fetch that
	// read right now would hold.
	pre := storage.NewPageWatchRepo(db)
	beforeWatch, err := pre.GetPageWatch(ctx, "p1", w.ID)
	require.NoError(t, err)
	prevHash, prevAt := beforeWatch.LastHash, beforeWatch.UpdatedAt

	// The winner: a changed fetch through the service (obs + page_changed).
	winner, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("newer body"), ContentType: "text/html",
		FetchedAt: now.Add(time.Second), ScanID: "scan_seq",
	})
	require.NoError(t, err)
	require.True(t, winner.Recorded)

	// The stale writer replays its pre-winner decision directly through the
	// repository (exactly the state a racing fetch held before the winner).
	_, err = pre.RecordPageFetch(ctx, storage.PageFetchInput{
		ProjectID: "p1", WatchID: w.ID, ScanID: "scan_seq", URL: w.URL,
		StatusCode: 200, BodyHash: pagewatch.HashBody([]byte("stale older body")),
		Body: []byte("stale older body"), ContentType: "text/html", Length: 17,
		ChangeKind: storage.ChangeKindBody, FetchedAt: now.Add(2 * time.Second),
		Changed: true, RecordObservation: true, NotifyChange: true,
		PrevHash: prevHash, PrevUpdatedAt: prevAt,
	})
	require.ErrorIs(t, err, storage.ErrPageFetchConflict)

	history, err := svc.ListObservations(ctx, "p1", w.ID, 10, 0)
	require.NoError(t, err)
	require.Len(t, history, 2, "baseline + winner; the stale fetch must not append history")
	require.Equal(t, pagewatch.HashBody([]byte("newer body")), history[0].BodyHash, "newest first: the winner's body stays latest")
	watch, err := svc.GetWatch(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, pagewatch.HashBody([]byte("newer body")), watch.LastHash)
	var events int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scan_event WHERE type = $1`, storage.PageWatchEventChanged).Scan(&events))
	require.Equal(t, 1, events, "one changed fetch, one event — the stale loser notified nothing")
}

// TestRunRetentionOnce pins the retention semantics on one pass:
//   - observations older than the window are deleted, except each watch's
//     newest keepPerWatch rows (a quiet watch never loses its baseline);
//   - afterwards only UNREFERENCED blobs are reclaimed: the watch's
//     last_hash body and any body referenced by an asset attrs body_hash
//     (sensitive-scan evidence) survive;
//   - retentionDays = 0 disables the pass entirely.
func TestRunRetentionOnce(t *testing.T) {
	svc, db, ctx, now := newFixture(t)
	w := createWatch(t, svc, ctx)

	// Five distinct bodies, ALL older than the window the pass will use
	// (cutoff = now-1d; the fixture clock is frozen at `now`).
	bodies := []string{"b0", "b1", "b2", "b3", "b4"}
	hashes := make(map[string]string, len(bodies))
	for i, b := range bodies {
		res, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
			StatusCode: 200, Body: []byte(b), ContentType: "text/html",
			FetchedAt: now.AddDate(0, 0, -50+i),
		})
		require.NoError(t, err)
		require.True(t, res.Recorded)
		hashes[b] = res.BodyHash
	}
	// Blobs carry the repository's wall-clock created_at (retention prunes in
	// wall-clock terms); backdate them onto the fixture timeline so the
	// frozen service clock's cutoff governs the reclaim decision too.
	_, err := db.ExecContext(ctx, `UPDATE content_blob SET created_at = $1`, "2025-01-01T00:00:00Z")
	require.NoError(t, err)

	// A secret asset referencing b1's body as sensitive evidence — the
	// retention must never reclaim a blob an asset still points at.
	store := storage.NewStore(db)
	require.NoError(t, store.UpsertAsset(ctx, &asset.Asset{
		ID: "asset-ev", ProjectID: "p1", Type: asset.TypeSecret, Value: "AKIAIOSFODNN7EXAMPLE",
		Attrs: map[string]any{"kind": "aws-access-key-id", "body_hash": hashes["b1"]},
		Tags:  []string{}, Source: "sensitive_scan", FirstSeen: now, LastSeen: now,
	}))

	// Disabled: retentionDays = 0 touches nothing.
	zero, err := svc.RunRetentionOnce(ctx, 0, pagewatch.DefaultRetentionKeepPerWatch)
	require.NoError(t, err)
	require.Zero(t, zero.ObservationsDeleted)
	require.Zero(t, zero.BlobsDeleted)
	count, err := svc.CountObservations(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, 5, count)

	// One pass: keep the newest 2 of the 5 (all older than the 1-day
	// window), delete 3 observations; then reclaim only unreferenced blobs
	// (b0, b2 die; b1 lives on via the asset, b3/b4 via the kept
	// observations and b4 via watch.last_hash).
	res, err := svc.RunRetentionOnce(ctx, 1, 2)
	require.NoError(t, err)
	require.Equal(t, int64(3), res.ObservationsDeleted)
	require.Equal(t, int64(2), res.BlobsDeleted)

	count, err = svc.CountObservations(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, 2, count, "the newest keepPerWatch observations survive the time cap")
	history, err := svc.ListObservations(ctx, "p1", w.ID, 10, 0)
	require.NoError(t, err)
	require.Equal(t, hashes["b4"], history[0].BodyHash, "newest first")
	require.Equal(t, hashes["b3"], history[1].BodyHash)

	for body, want := range map[string]bool{"b0": false, "b1": true, "b2": false, "b3": true, "b4": true} {
		repo := storage.NewPageWatchRepo(db)
		_, err := repo.GetContentBlob(ctx, hashes[body])
		if want {
			require.NoError(t, err, "blob %s must survive retention (referenced)", body)
		} else {
			require.ErrorIs(t, err, storage.ErrContentNotFound, "blob %s must be reclaimed (unreferenced)", body)
		}
	}

	// Invalid keep is rejected before anything is touched.
	_, err = svc.RunRetentionOnce(ctx, 1, -1)
	require.Error(t, err)
}
