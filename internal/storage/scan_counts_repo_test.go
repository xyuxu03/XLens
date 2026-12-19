package storage_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

func TestScanCountsByProjectAndStatus(t *testing.T) {
	st, db, ctx := newDashboardStore(t)
	createDashboardProject(t, st, ctx, "p1")
	createDashboardProject(t, st, ctx, "p2")
	day := dashboardDay("2026-11-03")
	putDashboardScan(t, st, db, ctx, "s1", "p1", model.ScanCompleted, day, &day)
	putDashboardScan(t, st, db, ctx, "s2", "p1", model.ScanRunning, day, nil)
	putDashboardScan(t, st, db, ctx, "s3", "p1", model.ScanPaused, day, nil)
	putDashboardScan(t, st, db, ctx, "s4", "p2", model.ScanFailed, day, &day)

	byProject, err := st.ScanCountsByProject(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]int{"p1": 3, "p2": 1}, byProject)

	p1, err := st.ScanStatusCounts(ctx, "p1")
	require.NoError(t, err)
	require.Equal(t, map[string]int{"completed": 1, "running": 1, "paused": 1}, p1)

	all, err := st.ScanStatusCounts(ctx, "")
	require.NoError(t, err)
	require.Equal(t, map[string]int{"completed": 1, "running": 1, "paused": 1, "failed": 1}, all)

	// The dashboard aggregate reuses exactly the same grouping query.
	dashboard, err := st.DashboardScanStatusCounts(ctx, "p1")
	require.NoError(t, err)
	require.Equal(t, p1, dashboard)
}
