package storage_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/intel"
	"github.com/xyuxu/xlens/internal/storage"
)

var _ intel.DashboardStore = (*storage.Store)(nil)

func newDashboardStore(t *testing.T) (*storage.Store, *sql.DB, context.Context) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dashboard.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return storage.NewStore(db), db, ctx
}

func createDashboardProject(t *testing.T, st *storage.Store, ctx context.Context, id string) {
	t.Helper()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: id, Name: id, CreatedAt: time.Now().UTC()}))
}

func putDashboardAsset(t *testing.T, st *storage.Store, ctx context.Context, projectID string, typ asset.Type, value string, attrs map[string]any, firstSeen time.Time) {
	t.Helper()
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{
		ID: asset.ID(projectID, typ, value), ProjectID: projectID, Type: typ, Value: value,
		Attrs: attrs, FirstSeen: firstSeen, LastSeen: firstSeen,
	}))
}

func putDashboardScan(t *testing.T, st *storage.Store, db *sql.DB, ctx context.Context, id, projectID string, status model.ScanStatus, createdAt time.Time, finishedAt *time.Time) {
	t.Helper()
	require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{
		ID: "ts_" + id, ProjectID: projectID, Name: id, Origin: "inline", CreatedAt: createdAt,
	}, nil))
	require.NoError(t, st.CreateScan(ctx, &model.Scan{
		ID: id, ProjectID: projectID, TargetSetID: "ts_" + id, Pipeline: "full_recon",
		Status: model.ScanPending, CreatedAt: createdAt,
	}))
	var finished any
	if finishedAt != nil {
		finished = finishedAt.UTC().Format(time.RFC3339Nano)
	}
	_, err := db.ExecContext(ctx, `UPDATE scan SET status = ?, created_at = ?, finished_at = ? WHERE id = ?`,
		string(status), createdAt.UTC().Format(time.RFC3339Nano), finished, id)
	require.NoError(t, err)
}

func dashboardDay(value string) time.Time {
	day, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return day
}

func TestDashboardRepoAggregatesFullData(t *testing.T) {
	st, db, ctx := newDashboardStore(t)
	createDashboardProject(t, st, ctx, "p1")
	createDashboardProject(t, st, ctx, "p2")

	putDashboardAsset(t, st, ctx, "p1", asset.TypeDomain, "example.com", nil, dashboardDay("2026-11-01"))
	putDashboardAsset(t, st, ctx, "p1", asset.TypeVulnerability, "critical@example.com", map[string]any{"severity": "CRITICAL"}, dashboardDay("2026-11-01"))
	putDashboardAsset(t, st, ctx, "p1", asset.TypeVulnerability, "high@example.com", map[string]any{"severity": "high"}, dashboardDay("2026-11-02"))
	putDashboardAsset(t, st, ctx, "p1", asset.TypeVulnerability, "unknown@example.com", nil, dashboardDay("2026-11-03"))
	putDashboardAsset(t, st, ctx, "p1", asset.TypeTechnology, "nginx", nil, dashboardDay("2026-11-03"))
	putDashboardAsset(t, st, ctx, "p2", asset.TypeVulnerability, "other@example.com", map[string]any{"severity": "critical"}, dashboardDay("2026-11-02"))
	// Outside the requested trend window, but still part of full totals.
	putDashboardAsset(t, st, ctx, "p1", asset.TypeIP, "192.0.2.1", nil, dashboardDay("2026-10-01"))

	assetCounts, err := st.DashboardAssetCounts(ctx, "p1")
	require.NoError(t, err)
	require.Equal(t, map[string]int{"domain": 1, "vulnerability": 3, "technology": 1, "ip": 1}, assetCounts)
	severityCounts, err := st.DashboardSeverityCounts(ctx, "p1")
	require.NoError(t, err)
	require.Equal(t, map[string]int{"critical": 1, "high": 1, "unknown": 1}, severityCounts)

	nov1 := dashboardDay("2026-11-01")
	nov2 := dashboardDay("2026-11-02")
	nov3 := dashboardDay("2026-11-03")
	putDashboardScan(t, st, db, ctx, "s1", "p1", model.ScanCompleted, nov1, &nov2)
	putDashboardScan(t, st, db, ctx, "s2", "p1", model.ScanFailed, nov2, &nov3)
	putDashboardScan(t, st, db, ctx, "s3", "p1", model.ScanRunning, nov3, nil)
	putDashboardScan(t, st, db, ctx, "s4", "p1", model.ScanCompleted, dashboardDay("2026-10-30"), &nov1)
	putDashboardScan(t, st, db, ctx, "s5", "p2", model.ScanCompleted, nov2, &nov2)

	statusCounts, err := st.DashboardScanStatusCounts(ctx, "p1")
	require.NoError(t, err)
	require.Equal(t, map[string]int{"completed": 2, "failed": 1, "running": 1}, statusCounts)

	since := dashboardDay("2026-11-01")
	before := dashboardDay("2026-11-04")
	assetDaily, vulnerabilityDaily, err := st.DashboardAssetDailyCounts(ctx, "p1", since, before)
	require.NoError(t, err)
	require.Equal(t, map[string]int{"2026-11-01": 2, "2026-11-02": 1, "2026-11-03": 2}, assetDaily)
	require.Equal(t, map[string]int{"2026-11-01": 1, "2026-11-02": 1, "2026-11-03": 1}, vulnerabilityDaily)
	created, completed, failed, err := st.DashboardScanDailyCounts(ctx, "p1", since, before)
	require.NoError(t, err)
	require.Equal(t, map[string]int{"2026-11-01": 1, "2026-11-02": 1, "2026-11-03": 1}, created)
	require.Equal(t, map[string]int{"2026-11-01": 1, "2026-11-02": 1}, completed)
	require.Equal(t, map[string]int{"2026-11-03": 1}, failed)
}

func TestDashboardRepoTechnologyTopFive(t *testing.T) {
	st, _, ctx := newDashboardStore(t)
	for i := 1; i <= 6; i++ {
		createDashboardProject(t, st, ctx, "p"+string(rune('0'+i)))
	}
	now := dashboardDay("2026-11-03")
	// The same technology can occur once per project. Arrange global counts of
	// 6,5,4,3,2,1 while p1 contains every technology exactly once.
	for i, count := range []int{6, 5, 4, 3, 2, 1} {
		name := string(rune('a' + i))
		for n := 1; n <= count; n++ {
			projectID := "p" + string(rune('0'+n))
			putDashboardAsset(t, st, ctx, projectID, asset.TypeTechnology, name, nil, now)
		}
	}

	top, err := st.DashboardTechnologyTop(ctx, "p1", 5)
	require.NoError(t, err)
	require.Len(t, top, 5)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		require.Equal(t, 1, top[name])
	}
	require.NotContains(t, top, "f")
	global, err := st.DashboardTechnologyTop(ctx, "", 5)
	require.NoError(t, err)
	require.Equal(t, map[string]int{"a": 6, "b": 5, "c": 4, "d": 3, "e": 2}, global)
}

func TestDashboardRepoGlobalEventCursors(t *testing.T) {
	st, db, ctx := newDashboardStore(t)
	createDashboardProject(t, st, ctx, "p1")
	now := dashboardDay("2026-11-03")
	putDashboardScan(t, st, db, ctx, "s1", "p1", model.ScanRunning, now, nil)

	types := []string{"scan_started", "asset_discovered", "scan_completed", "asset_discovered", "scan_failed"}
	seqs := make([]int64, 0, len(types))
	for i, typ := range types {
		seq, err := st.AppendEvent(ctx, &model.ScanEvent{
			ScanID: "s1", Type: typ, CreatedAt: now.Add(time.Duration(i) * time.Second),
			Payload: map[string]any{"token": "raw-secret", "index": i},
		})
		require.NoError(t, err)
		seqs = append(seqs, seq)
	}

	recent, err := st.RecentEvents(ctx, 0, 3, "")
	require.NoError(t, err)
	require.Len(t, recent, 3)
	require.Equal(t, []int64{seqs[4], seqs[3], seqs[2]}, []int64{recent[0].Seq, recent[1].Seq, recent[2].Seq})
	require.Equal(t, "raw-secret", recent[2].Payload["token"])

	earlier, err := st.RecentEvents(ctx, seqs[3], 10, "")
	require.NoError(t, err)
	require.Len(t, earlier, 3)
	require.Equal(t, seqs[2], earlier[0].Seq)
	require.Equal(t, seqs[0], earlier[2].Seq)

	latest, err := st.LatestEvents(ctx, seqs[1], 2, "")
	require.NoError(t, err)
	require.Len(t, latest, 2)
	require.Equal(t, seqs[2], latest[0].Seq)
	require.Equal(t, seqs[3], latest[1].Seq)

	assetsOnly, err := st.LatestEvents(ctx, 0, 10, "asset_discovered")
	require.NoError(t, err)
	require.Len(t, assetsOnly, 2)
	require.Equal(t, seqs[1], assetsOnly[0].Seq)
	require.Equal(t, seqs[3], assetsOnly[1].Seq)
}
