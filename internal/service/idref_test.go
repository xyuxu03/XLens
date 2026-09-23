package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func newScanSvc(st *mem.Store) *service.ScanService {
	return service.NewScanService(st, st, st, planner.New(nil),
		scheduler.New(st, queue.New(st), scheduler.Config{}, quietLog()), nil, "", quietLog())
}

// TestProjectDualAddressing: projects resolve by full id and public seq.
func TestProjectDualAddressing(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	p1 := &asset.Project{ID: "proj_a", Name: "one", CreatedAt: time.Now()}
	p2 := &asset.Project{ID: "proj_b", Name: "two", CreatedAt: time.Now()}
	require.NoError(t, st.CreateProject(ctx, p1))
	require.NoError(t, st.CreateProject(ctx, p2))
	require.Equal(t, 1, p1.Seq)
	require.Equal(t, 2, p2.Seq)

	projSvc := service.NewProjectService(st)
	bySeq, err := projSvc.Get(ctx, "1")
	require.NoError(t, err)
	require.Equal(t, "proj_a", bySeq.ID)
	byID, err := projSvc.Get(ctx, "proj_a")
	require.NoError(t, err)
	require.Equal(t, 1, byID.Seq)
	require.Equal(t, "proj_a", byID.ID)

	// ResolveID maps both forms onto the internal id; empty passes through.
	id, err := projSvc.ResolveID(ctx, "2")
	require.NoError(t, err)
	require.Equal(t, "proj_b", id)
	id, err = projSvc.ResolveID(ctx, "proj_b")
	require.NoError(t, err)
	require.Equal(t, "proj_b", id)
	id, err = projSvc.ResolveID(ctx, "")
	require.NoError(t, err)
	require.Equal(t, "", id)

	_, err = projSvc.Get(ctx, "99")
	require.ErrorIs(t, err, model.ErrNotFound)
}

// TestScanDualAddressing: scans resolve by full id and public seq.
func TestScanDualAddressing(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_a", Name: "one"}))
	sc1 := &model.Scan{ID: "scan_a", ProjectID: "proj_a", Pipeline: "network", Status: model.ScanCompleted}
	sc2 := &model.Scan{ID: "scan_b", ProjectID: "proj_a", Pipeline: "web", Status: model.ScanRunning}
	require.NoError(t, st.CreateScan(ctx, sc1))
	require.NoError(t, st.CreateScan(ctx, sc2))
	require.Equal(t, 1, sc1.Seq)
	require.Equal(t, 2, sc2.Seq)

	svc := newScanSvc(st)
	d1, err := svc.Get(ctx, "2")
	require.NoError(t, err)
	require.Equal(t, "scan_b", d1.ID)
	d2, err := svc.Get(ctx, "scan_a")
	require.NoError(t, err)
	require.Equal(t, 1, d2.Seq)

	_, err = svc.Get(ctx, "3")
	require.ErrorIs(t, err, model.ErrNotFound)

	// Create accepts the seq form for project_id (the full id works as-is).
	res, err := svc.Create(ctx, service.CreateScanRequest{
		ProjectID: "1", Targets: []string{"example.com"}, Pipeline: "dns", Preset: "normal",
	})
	require.NoError(t, err)
	require.Equal(t, "proj_a", res.Scan.ProjectID)
}
