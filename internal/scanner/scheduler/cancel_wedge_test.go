package scheduler_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestCancelSweepsLateQueuedJobs is the deterministic regression guard for
// the cancel wedge: a job that lands in `queued` AFTER the cancel sweep
// (stage materialization racing the sweep, or an interrupted worker's
// retry-requeue) is invisible to the lease filter — cancelling scans are
// excluded there — and finishCancelling used to wait for it forever,
// wedging the scan in `cancelling` (which 409-blocks project deletion).
// The scheduler must re-sweep late-queued jobs and settle the scan.
func TestCancelSweepsLateQueuedJobs(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "wedge"}))
	q := queue.New(store, queue.WithLeaseTTL(5*time.Second))
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 5 * time.Millisecond}, nil).
		WithCancels(cancel.New())

	// Seed the wedged state directly: a running scan with a running stage
	// and a queued job that appeared after the cancel sweep already ran —
	// i.e. the scan is cancelling but the job is plain queued (no worker
	// will ever lease it).
	require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{
		ID: "ts1", ProjectID: "p1", Name: "late", Count: 1, CreatedAt: time.Now(),
	}, nil))
	require.NoError(t, store.CreateScan(ctx, &model.Scan{
		ID: "sc-late", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "dns",
		Status: model.ScanCancelling, CreatedAt: time.Now(),
	}))
	require.NoError(t, store.CreateStage(ctx, &model.Stage{
		ID: "st-late", ScanID: "sc-late", Name: "resolve", Capability: "resolve",
		Status: model.StageRunning, CreatedAt: time.Now(),
	}))
	created, err := store.EnqueueJob(ctx, &model.Job{
		ID: "job-late", ScanID: "sc-late", StageID: "st-late", Capability: "resolve",
		InputKind: "resolve_names", Status: model.JobQueued, MaxAttempts: 2, CreatedAt: time.Now(),
	})
	require.True(t, created)
	require.NoError(t, err)

	runCtx, stop := context.WithCancel(ctx)
	t.Cleanup(stop)
	go func() { _ = sch.Run(runCtx) }()

	require.Eventually(t, func() bool {
		sc, err := store.GetScan(ctx, "sc-late")
		return err == nil && sc.Status == model.ScanCancelled
	}, 5*time.Second, 20*time.Millisecond, "late-queued job wedged the cancelling scan")

	j, err := store.GetJob(ctx, "job-late")
	require.NoError(t, err)
	require.Equal(t, model.JobCancelled, j.Status)
	st, err := store.GetStage(ctx, "st-late")
	require.NoError(t, err)
	require.Equal(t, model.StageCancelled, st.Status)
}
