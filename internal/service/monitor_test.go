package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestMonitorChangesNewUpdateRemoved(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_m", Name: "monitor"}))
	scans := newScanSvc(st)
	schedSvc := service.NewScheduleService(st, st, quietLog())
	sched, err := schedSvc.Create(ctx, service.CreateScheduleRequest{
		ProjectID: "proj_m", Name: "watch", Strategy: "subdomain",
		Targets: []string{"example.com"}, Kind: "monitor", Cron: "0 3 * * *",
	})
	require.NoError(t, err)
	monitor := service.NewMonitorService(st, st, scans, schedSvc)

	scan1 := createMonitorScan(t, ctx, st, scans, sched.ID)
	recordObs(t, ctx, st, scan1.ID, "a.example.com", map[string]any{"title": "old"})
	recordObs(t, ctx, st, scan1.ID, "gone.example.com", map[string]any{"title": "gone"})
	require.NoError(t, st.UpdateScanStatus(ctx, scan1.ID, model.ScanCompleted, ""))

	time.Sleep(2 * time.Millisecond)
	scan2 := createMonitorScan(t, ctx, st, scans, sched.ID)
	recordObs(t, ctx, st, scan2.ID, "a.example.com", map[string]any{"title": "new"})
	recordObs(t, ctx, st, scan2.ID, "b.example.com", map[string]any{"title": "fresh"})
	require.NoError(t, st.UpdateScanStatus(ctx, scan2.ID, model.ScanCompleted, ""))

	changes, err := monitor.Changes(ctx, sched.ID)
	require.NoError(t, err)
	byKey := map[string]*model.AssetChange{}
	for _, c := range changes {
		byKey[string(c.AssetType)+" "+c.AssetKey] = c
	}
	require.Equal(t, model.ChangeUpdate, byKey["subdomain a.example.com"].ChangeType)
	require.Equal(t, model.ChangeNew, byKey["subdomain b.example.com"].ChangeType)
	require.Equal(t, model.ChangeRemoved, byKey["subdomain gone.example.com"].ChangeType)

	// Idempotent: a second read does not duplicate rows.
	again, err := monitor.Changes(ctx, sched.ID)
	require.NoError(t, err)
	require.Len(t, again, len(changes))
}

func createMonitorScan(t *testing.T, ctx context.Context, st *mem.Store, scans *service.ScanService, scheduleID string) *model.Scan {
	t.Helper()
	res, err := scans.Create(ctx, service.CreateScanRequest{
		ProjectID: "proj_m", Name: "watch-run", Targets: []string{"example.com"},
		Strategy: "subdomain", ScheduleID: scheduleID, Confirm: true,
	})
	require.NoError(t, err)
	require.NotNil(t, res.Scan)
	require.Equal(t, scheduleID, res.Scan.ScheduleID)
	return res.Scan
}

func recordObs(t *testing.T, ctx context.Context, st *mem.Store, scanID, value string, attrs map[string]any) {
	t.Helper()
	require.NoError(t, st.RecordObservation(ctx, &model.Observation{
		ID: "obs_" + scanID + "_" + value, ScanID: scanID,
		SubjectType: asset.TypeSubdomain, SubjectValue: value,
		State: "alive", Attrs: attrs, ObservedAt: time.Now(),
	}))
}
