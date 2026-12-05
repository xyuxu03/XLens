package orchestration_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestScheduleCRUDAndValidation(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ss := servicetest.NewSchedSvc(st, servicetest.NewScanSvc(st), now)

	sc, err := ss.Create(ctx, orchestration.CreateScheduleRequest{
		ProjectID: "proj_p", Strategy: "subdomain", Targets: []string{"example.com"}, Cron: "0 3 * * *",
	})
	require.NoError(t, err)
	require.Equal(t, 1, sc.Seq)
	require.NotNil(t, sc.NextRunAt)
	require.Equal(t, time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC), *sc.NextRunAt)

	// Resolve by seq.
	bySeq, err := ss.Resolve(ctx, "1")
	require.NoError(t, err)
	require.Equal(t, sc.ID, bySeq.ID)

	// Bad cron / missing scan source / missing targets rejected.
	_, err = ss.Create(ctx, orchestration.CreateScheduleRequest{ProjectID: "proj_p", Strategy: "web", Targets: []string{"x.com"}, Cron: "bad"})
	require.Error(t, err)
	_, err = ss.Create(ctx, orchestration.CreateScheduleRequest{ProjectID: "proj_p", Targets: []string{"x.com"}, Cron: "0 * * * *"})
	require.Error(t, err)
	_, err = ss.Create(ctx, orchestration.CreateScheduleRequest{ProjectID: "proj_p", Strategy: "nope", Targets: []string{"x.com"}, Cron: "0 * * * *"})
	require.Error(t, err)
	// Schedules reference built-in templates only: custom pipelines were
	// removed with the mutable-DAG executor, so an unknown pipeline name is
	// rejected at create/update time (not at fire time).
	_, err = ss.Create(ctx, orchestration.CreateScheduleRequest{ProjectID: "proj_p", Pipeline: "my-recon", Targets: []string{"x.com"}, Cron: "0 * * * *"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown pipeline")
	// Legacy multi-stage template names are deleted from the registry:
	// discovery strategies compile their fixed recipes internally
	// (internal/recon), so the old names must be rejected for new schedules,
	// matching the scan-create gate.
	_, err = ss.Create(ctx, orchestration.CreateScheduleRequest{ProjectID: "proj_p", Pipeline: "full_recon", Targets: []string{"x.com"}, Cron: "0 * * * *"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown pipeline")
	_, err = ss.Create(ctx, orchestration.CreateScheduleRequest{ProjectID: "proj_p", Pipeline: "web_discovery", Targets: []string{"x.com"}, Cron: "0 * * * *"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown pipeline")
	pipe, err := ss.Create(ctx, orchestration.CreateScheduleRequest{ProjectID: "proj_p", Pipeline: "dns", Targets: []string{"x.com"}, Cron: "0 4 * * *"})
	require.NoError(t, err)
	require.Equal(t, "dns", pipe.Pipeline)

	// Toggle off → no next run; on → recomputed.
	off, err := ss.SetEnabled(ctx, sc.ID, false)
	require.NoError(t, err)
	require.Nil(t, off.NextRunAt)
	on, err := ss.SetEnabled(ctx, sc.ID, true)
	require.NoError(t, err)
	require.NotNil(t, on.NextRunAt)

	// Update + delete.
	upd, err := ss.Update(ctx, sc.ID, orchestration.CreateScheduleRequest{
		ProjectID: "proj_p", Strategy: "web", Targets: []string{"example.com"}, Cron: "*/10 * * * *",
	})
	require.NoError(t, err)
	require.Equal(t, "web", upd.Strategy)
	require.NoError(t, ss.Delete(ctx, sc.ID))
	_, err = ss.Get(ctx, sc.ID)
	require.Error(t, err)
}

// Fire creates a real scan through the scan service and records the run.
func TestScheduleFireCreatesScan(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ss := servicetest.NewSchedSvc(st, servicetest.NewScanSvc(st), now)

	sc, err := ss.Create(ctx, orchestration.CreateScheduleRequest{
		ProjectID: "proj_p", Name: "hourly-sub", Strategy: "subdomain", Targets: []string{"example.com"}, Cron: "0 * * * *",
	})
	require.NoError(t, err)

	require.NoError(t, ss.Fire(ctx, sc))
	got, err := ss.Get(ctx, sc.ID)
	require.NoError(t, err)
	require.Equal(t, 1, got.RunCount)
	require.NotEmpty(t, got.LastScanID)
	require.Empty(t, got.LastError)
	require.Equal(t, time.Date(2026, 1, 1, 13, 0, 0, 0, time.UTC), *got.NextRunAt)

	// The scan exists and carries the strategy.
	scan, err := st.GetScan(ctx, got.LastScanID)
	require.NoError(t, err)
	require.Equal(t, "subdomain", scan.Pipeline)

	// Due listing picks it up when the time comes.
	due, err := ss.ListDue(ctx, now.Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, due, 1)
}

func TestScheduleConcurrentFireClaimsOnlyOneRun(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ss := servicetest.NewSchedSvc(st, servicetest.NewScanSvc(st), now)
	sc, err := ss.Create(ctx, orchestration.CreateScheduleRequest{
		ProjectID: "proj_p", Strategy: "subdomain", Targets: []string{"example.com"}, Cron: "0 * * * *",
	})
	require.NoError(t, err)

	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- ss.Fire(ctx, sc)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	var succeeded, conflicted int
	for err := range errs {
		if err == nil {
			succeeded++
		} else {
			conflicted++
		}
	}
	require.Equal(t, 1, succeeded)
	require.Equal(t, 1, conflicted)
	got, err := ss.Get(ctx, sc.ID)
	require.NoError(t, err)
	require.Equal(t, 1, got.RunCount)
	scans, err := st.ListScans(ctx, model.ScanQuery{ScheduleID: sc.ID})
	require.NoError(t, err)
	require.Len(t, scans, 1)
}
