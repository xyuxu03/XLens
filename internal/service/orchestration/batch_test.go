package orchestration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func newBatchSvc(t *testing.T) (*storage.Store, *orchestration.BatchService, *scan.ScanService) {
	t.Helper()
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_b", Name: "batch"}))
	scans := servicetest.NewScanSvc(st)
	return st, orchestration.NewBatchService(st, scans), scans
}

func TestBatchFansOutIndependentScans(t *testing.T) {
	ctx := context.Background()
	st, batches, _ := newBatchSvc(t)

	view, err := batches.Create(ctx, orchestration.CreateBatchRequest{
		ProjectID: "proj_b", Name: "two targets",
		Targets:  []string{"a.example.com", "b.example.com"},
		Strategy: "web", Preset: "normal",
	})
	require.NoError(t, err)
	require.Len(t, view.Scans, 2)
	require.Empty(t, view.Errors)
	require.Equal(t, model.BatchRunning, view.Batch.Status)
	require.Len(t, view.Batch.ScanIDs, 2)

	for _, sc := range view.Scans {
		require.Equal(t, view.Batch.ID, sc.BatchID)
		require.NotEmpty(t, sc.TargetSetID, "each batch child owns its own target set")
	}
	// Dual addressing: batch resolves by public seq too.
	bySeq, err := batches.Get(ctx, "1")
	require.NoError(t, err)
	require.Equal(t, view.Batch.ID, bySeq.Batch.ID)

	// One target fails, the other completes: the batch is partial, not stuck.
	require.NoError(t, st.UpdateScanStatus(ctx, view.Scans[0].ID, model.ScanCompleted, ""))
	require.NoError(t, st.UpdateScanStatus(ctx, view.Scans[1].ID, model.ScanFailed, "boom"))
	got, err := batches.Get(ctx, view.Batch.ID)
	require.NoError(t, err)
	require.Equal(t, model.BatchPartial, got.Batch.Status)
	require.NotNil(t, got.Batch.FinishedAt)
}

func TestBatchRequiresExpansionConfirmationBeforeCreatingAnything(t *testing.T) {
	ctx := context.Background()
	st, _, _ := newBatchSvc(t)
	scans := scan.NewScanService(st, st, st, planner.New(mapcidr.New()),
		scheduler.New(st, queue.New(st), scheduler.Config{}, servicetest.QuietLog()), nil, servicetest.QuietLog())
	batches := orchestration.NewBatchService(st, scans)

	preview, err := batches.Create(ctx, orchestration.CreateBatchRequest{
		ProjectID: "proj_b", Name: "oversized",
		Targets: []string{"10.0.0.0/11"}, Strategy: "network", Preset: "normal",
	})
	if err == nil {
		t.Fatalf("expected confirmation, got preview=%+v estimates=%+v", preview, preview.Estimates)
	}
	require.ErrorIs(t, err, scan.ErrConfirmationRequired)
	require.NotNil(t, preview)
	require.True(t, preview.RequiresConfirmation)
	require.Nil(t, preview.Batch)
	require.Empty(t, preview.Scans)
	require.True(t, preview.Estimates["10.0.0.0/11"].RequiresConfirmation)
	batchesInDB, err := st.ListBatches(ctx, "proj_b", 100, 0)
	require.NoError(t, err)
	require.Empty(t, batchesInDB, "confirmation preview must not persist a batch")
	scansInDB, err := st.ListScans(ctx, model.ScanQuery{ProjectID: "proj_b", Limit: 100})
	require.NoError(t, err)
	require.Empty(t, scansInDB, "confirmation preview must not persist child scans")

	created, err := batches.Create(ctx, orchestration.CreateBatchRequest{
		ProjectID: "proj_b", Name: "oversized",
		Targets: []string{"10.0.0.0/11"}, Strategy: "network", Preset: "normal", Confirm: true,
	})
	require.NoError(t, err)
	require.Len(t, created.Scans, 1)
}

func TestBatchStopDoesNotTouchTerminalSiblings(t *testing.T) {
	ctx := context.Background()
	st, batches, _ := newBatchSvc(t)

	view, err := batches.Create(ctx, orchestration.CreateBatchRequest{
		ProjectID: "proj_b", Name: "stop",
		Targets:  []string{"a.example.com", "b.example.com"},
		Strategy: "web", Preset: "normal",
	})
	require.NoError(t, err)
	require.NoError(t, st.UpdateScanStatus(ctx, view.Scans[0].ID, model.ScanCompleted, ""))

	stopped, err := batches.Stop(ctx, view.Batch.ID)
	require.NoError(t, err)
	require.Equal(t, model.BatchCancelled, stopped.Batch.Status)
	// The completed sibling keeps its terminal status.
	completed, err := st.GetScan(ctx, view.Scans[0].ID)
	require.NoError(t, err)
	require.Equal(t, model.ScanCompleted, completed.Status)
}
