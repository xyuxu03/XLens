package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func newSchedSvc(st *mem.Store, scans *service.ScanService, now time.Time) *service.ScheduleService {
	return service.NewScheduleService(st, st, quietLog()).WithScans(scans).WithClock(func() time.Time { return now })
}

func TestScheduleCRUDAndValidation(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ss := newSchedSvc(st, newScanSvc(st), now)

	sc, err := ss.Create(ctx, service.CreateScheduleRequest{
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
	_, err = ss.Create(ctx, service.CreateScheduleRequest{ProjectID: "proj_p", Strategy: "web", Targets: []string{"x.com"}, Cron: "bad"})
	require.Error(t, err)
	_, err = ss.Create(ctx, service.CreateScheduleRequest{ProjectID: "proj_p", Targets: []string{"x.com"}, Cron: "0 * * * *"})
	require.Error(t, err)
	_, err = ss.Create(ctx, service.CreateScheduleRequest{ProjectID: "proj_p", Strategy: "nope", Targets: []string{"x.com"}, Cron: "0 * * * *"})
	require.Error(t, err)

	// Toggle off → no next run; on → recomputed.
	off, err := ss.SetEnabled(ctx, sc.ID, false)
	require.NoError(t, err)
	require.Nil(t, off.NextRunAt)
	on, err := ss.SetEnabled(ctx, sc.ID, true)
	require.NoError(t, err)
	require.NotNil(t, on.NextRunAt)

	// Update + delete.
	upd, err := ss.Update(ctx, sc.ID, service.CreateScheduleRequest{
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
	st := mem.New()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ss := newSchedSvc(st, newScanSvc(st), now)

	sc, err := ss.Create(ctx, service.CreateScheduleRequest{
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
