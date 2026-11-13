package storage_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// TestCreateScanAggregateRollsBackOnStageFailure pins the atomicity guarantee:
// when a stage insert fails mid-plan, the target set and scan written earlier in
// the same call must not survive. Before the aggregate method, Create wrote
// target_set → scan → stages as independent statements, so this failure left an
// orphaned scan behind and a retry produced a second copy.
func TestCreateScanAggregateRollsBackOnStageFailure(t *testing.T) {
	st, ctx := newStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))

	// First aggregate establishes stage "st-1".
	require.NoError(t, st.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts1", ProjectID: "p1", Name: "n", Origin: "inline", CreatedAt: now},
		nil,
		&model.Scan{ID: "sc1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "p", Status: model.ScanPending, CreatedAt: now},
		[]*model.Stage{{ID: "st-1", ScanID: "sc1", Name: "n", Capability: "c", Status: model.StagePending, CreatedAt: now}},
	))

	// Second aggregate reuses the stage id: the stage INSERT hits the primary
	// key, which must roll the whole call back.
	err := st.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts2", ProjectID: "p1", Name: "n", Origin: "inline", CreatedAt: now},
		nil,
		&model.Scan{ID: "sc2", ProjectID: "p1", TargetSetID: "ts2", Pipeline: "p", Status: model.ScanPending, CreatedAt: now},
		[]*model.Stage{{ID: "st-1", ScanID: "sc2", Name: "n", Capability: "c", Status: model.StagePending, CreatedAt: now}},
	)
	require.Error(t, err)

	_, err = st.GetTargetSet(ctx, "ts2")
	require.ErrorIs(t, err, model.ErrNotFound, "target set must be rolled back")
	_, err = st.GetScan(ctx, "sc2")
	require.ErrorIs(t, err, model.ErrNotFound, "scan must be rolled back")
	_, err = st.GetStage(ctx, "st-1")
	require.NoError(t, err, "the pre-existing stage must survive")
	require.Equal(t, "sc1", func() string {
		stage, getErr := st.GetStage(ctx, "st-1")
		require.NoError(t, getErr)
		return stage.ScanID
	}())
}

// TestCreateScanAggregateAssignsSeq covers the happy path: the scan seq is
// assigned, the target rows are linked to their set, and the stages are
// retrievable.
func TestCreateScanAggregateAssignsSeq(t *testing.T) {
	st, ctx := newStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))

	targets := []*model.Target{
		{ID: "tg1", TargetSetID: "ts1", Seq: 1, Type: model.TargetDomain, Value: "scanme.sh", State: model.TargetStatePending},
	}
	sc := &model.Scan{ID: "sc1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "p", Status: model.ScanPending, CreatedAt: now}
	require.NoError(t, st.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts1", ProjectID: "p1", Name: "n", Origin: "inline", Count: 1, CreatedAt: now},
		targets, sc, []*model.Stage{
			{ID: "st-1", ScanID: "sc1", Name: "n", Capability: "c", Status: model.StagePending, CreatedAt: now},
		},
	))

	require.Positive(t, sc.Seq, "seq must be assigned")
	got, err := st.GetScan(ctx, "sc1")
	require.NoError(t, err)
	require.Equal(t, sc.Seq, got.Seq)

	list, err := st.ListTargets(ctx, "ts1", 0, 10)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "scanme.sh", list[0].Value)

	stages, err := st.ListStages(ctx, "sc1")
	require.NoError(t, err)
	require.Len(t, stages, 1)
}

// TestCreateScanAggregateRejectsConcurrentScheduledRuns pins the "one active
// scan per schedule" index: two Fire calls racing on the same schedule must
// produce exactly one scan. Before the index, both INSERTs succeeded and the
// schedule ran twice.
func TestCreateScanAggregateRejectsConcurrentScheduledRuns(t *testing.T) {
	st, ctx := newStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))

	mk := func(id string) error {
		return st.CreateScanAggregate(ctx,
			&model.TargetSet{ID: "ts-" + id, ProjectID: "p1", Name: "n", Origin: "inline", CreatedAt: now},
			nil,
			&model.Scan{ID: "sc-" + id, ProjectID: "p1", TargetSetID: "ts-" + id, Pipeline: "p", Status: model.ScanPending, ScheduleID: "sched-1", CreatedAt: now},
			nil,
		)
	}

	errs := make([]error, 2)
	start := make(chan struct{})
	done := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			defer func() { done <- struct{}{} }()
			<-start
			errs[i] = mk(string(rune('a' + i)))
		}(i)
	}
	close(start)
	<-done
	<-done

	var okCount, conflictCount int
	for _, err := range errs {
		switch {
		case err == nil:
			okCount++
		case errors.Is(err, model.ErrScheduleAlreadyRunning):
			conflictCount++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	require.Equal(t, 1, okCount, "exactly one scheduled run may win")
	require.Equal(t, 1, conflictCount)

	active, err := st.ListActiveScans(ctx)
	require.NoError(t, err)
	require.Len(t, active, 1)

	// A non-scheduled scan is not governed by the index.
	require.NoError(t, st.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts-manual", ProjectID: "p1", Name: "n", Origin: "inline", CreatedAt: now},
		nil,
		&model.Scan{ID: "sc-manual", ProjectID: "p1", TargetSetID: "ts-manual", Pipeline: "p", Status: model.ScanPending, CreatedAt: now},
		nil,
	))
}

// TestCreateScanAggregateAllowsRerunAfterTerminal verifies the index releases
// the schedule once the previous run reaches a terminal state.
func TestCreateScanAggregateAllowsRerunAfterTerminal(t *testing.T) {
	st, ctx := newStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: now}))

	mk := func(id string) error {
		return st.CreateScanAggregate(ctx,
			&model.TargetSet{ID: "ts-" + id, ProjectID: "p1", Name: "n", Origin: "inline", CreatedAt: now},
			nil,
			&model.Scan{ID: "sc-" + id, ProjectID: "p1", TargetSetID: "ts-" + id, Pipeline: "p", Status: model.ScanPending, ScheduleID: "sched-1", CreatedAt: now},
			nil,
		)
	}

	require.NoError(t, mk("a"))
	require.ErrorIs(t, mk("b"), model.ErrScheduleAlreadyRunning)

	require.NoError(t, st.UpdateScanStatus(ctx, "sc-a", model.ScanCompleted, ""))
	require.NoError(t, mk("c"))
}
