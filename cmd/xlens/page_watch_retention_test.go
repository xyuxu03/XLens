package main

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/config"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/pagewatch"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestPrunePageWatchesRetentionAssembly pins the cmd assembly contract of
// prunePageWatches — the retention loop wired next to the page-watch runner:
//   - the shared events.retention_days knob gates it; 0 disables the pass
//     entirely (nothing is touched);
//   - one synchronous pass per call (the background wrapper runs it once at
//     boot and then every 6 hours — tests drive the pass directly, no real
//     waiting);
//   - a pass deletes observation history older than the window except each
//     watch's newest floor (pagewatch.DefaultRetentionKeepPerWatch) and
//     reclaims only content blobs with no remaining reference.
func TestPrunePageWatchesRetentionAssembly(t *testing.T) {
	store, db := storagetest.OpenWithDB(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))

	svc := pagewatch.New(storage.NewPageWatchRepo(db), pagewatch.WithClock(func() time.Time { return now }))
	w, err := svc.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: "p1", URL: "https://example.com/ret", Kind: pagewatch.KindPage,
		Enabled: true, Interval: time.Minute,
	})
	require.NoError(t, err)

	// Twelve distinct bodies, every fetch OLDER than the 1-day window the
	// enabled pass will use (the fixture clock is frozen at `now`).
	const fetches = 12
	for i := 0; i < fetches; i++ {
		res, err := svc.RecordFetch(ctx, "p1", w.ID, pagewatch.FetchResult{
			StatusCode: 200, Body: []byte(fmt.Sprintf("ret-%02d", i)), ContentType: "text/html",
			FetchedAt: now.AddDate(0, 0, -50+i),
		})
		require.NoError(t, err)
		require.True(t, res.Recorded)
	}
	// Blobs carry the repository's wall-clock created_at (retention prunes in
	// wall-clock terms); backdate them onto the fixture timeline so the
	// frozen service clock's cutoff governs the reclaim decision too.
	_, err = db.ExecContext(ctx, `UPDATE content_blob SET created_at = $1`, "2025-01-01T00:00:00Z")
	require.NoError(t, err)

	// Disabled knob: events.retention_days = 0 — the janitor is a no-op.
	// (run() returns before any store access, so an already-cancelled
	// context is safe here.)
	disabled, cancel := context.WithCancel(ctx)
	cancel()
	prunePageWatches(disabled, svc, &config.Config{}, slog.Default())
	count, err := svc.CountObservations(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, fetches, count, "retention_days = 0 keeps everything")

	// Enabled knob: one synchronous pass runs before the (never reached)
	// 6h ticker; the short-lived context just ends the loop after it.
	enabled, ecancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer ecancel()
	prunePageWatches(enabled, svc, &config.Config{Events: config.EventsConfig{RetentionDays: 1}}, slog.Default())

	count, err = svc.CountObservations(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.Equal(t, pagewatch.DefaultRetentionKeepPerWatch, count,
		"history older than the window is pruned down to the per-watch newest floor")

	// Blobs: the kept observations plus watch.last_hash keep their bodies;
	// the two oldest are unreferenced and must be reclaimed.
	var blobs int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM content_blob`).Scan(&blobs))
	require.Equal(t, fetches-2, blobs, "only unreferenced bodies are reclaimed")

	// The watch's latest body is always among the survivors.
	_, _, _, ok, err := storage.NewPageWatchRepo(db).GetLatestPageContent(ctx, "p1", w.ID)
	require.NoError(t, err)
	require.True(t, ok, "the watch baseline survives retention")
}
