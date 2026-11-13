package intel

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
)

type fakeDashboardStore struct {
	assetCounts      map[string]int
	statusCounts     map[string]int
	severityCounts   map[string]int
	technologyCounts map[string]int
	assetDaily       map[string]int
	vulnerabilityDay map[string]int
	createdDaily     map[string]int
	completedDaily   map[string]int
	failedDaily      map[string]int
	recentScans      []*model.Scan

	projectID       string
	technologyLimit int
	since           time.Time
	before          time.Time
	scanQuery       model.ScanQuery
	beforeSeq       int64
	sinceSeq        int64
	eventLimit      int
	eventType       string
	events          []*model.ScanEvent
}

func (f *fakeDashboardStore) DashboardAssetCounts(_ context.Context, projectID string) (map[string]int, error) {
	f.projectID = projectID
	return f.assetCounts, nil
}
func (f *fakeDashboardStore) DashboardScanStatusCounts(context.Context, string) (map[string]int, error) {
	return f.statusCounts, nil
}
func (f *fakeDashboardStore) DashboardSeverityCounts(context.Context, string) (map[string]int, error) {
	return f.severityCounts, nil
}
func (f *fakeDashboardStore) DashboardTechnologyTop(_ context.Context, _ string, limit int) (map[string]int, error) {
	f.technologyLimit = limit
	return f.technologyCounts, nil
}
func (f *fakeDashboardStore) DashboardAssetDailyCounts(_ context.Context, _ string, since, before time.Time) (map[string]int, map[string]int, error) {
	f.since, f.before = since, before
	return f.assetDaily, f.vulnerabilityDay, nil
}
func (f *fakeDashboardStore) DashboardScanDailyCounts(_ context.Context, _ string, since, before time.Time) (map[string]int, map[string]int, map[string]int, error) {
	f.since, f.before = since, before
	return f.createdDaily, f.completedDaily, f.failedDaily, nil
}
func (f *fakeDashboardStore) ListScans(_ context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	f.scanQuery = q
	return f.recentScans, nil
}
func (f *fakeDashboardStore) RecentEvents(_ context.Context, beforeSeq int64, limit int, eventType string) ([]*model.ScanEvent, error) {
	f.beforeSeq, f.eventLimit, f.eventType = beforeSeq, limit, eventType
	return f.events, nil
}
func (f *fakeDashboardStore) LatestEvents(_ context.Context, sinceSeq int64, limit int, eventType string) ([]*model.ScanEvent, error) {
	f.sinceSeq, f.eventLimit, f.eventType = sinceSeq, limit, eventType
	return f.events, nil
}

func TestDashboardOverviewBuildsDenseTrendsFromFullAggregates(t *testing.T) {
	store := &fakeDashboardStore{
		assetCounts:    map[string]int{"vulnerability": 4, "domain": 2},
		statusCounts:   map[string]int{"running": 2, "completed": 7},
		severityCounts: map[string]int{"high": 3},
		technologyCounts: map[string]int{
			"nginx": 8, "react": 8, "apache": 5, "vue": 3, "jquery": 2, "ignored": 1,
		},
		assetDaily:       map[string]int{"2026-11-01": 4},
		vulnerabilityDay: map[string]int{"2026-11-01": 2},
		createdDaily:     map[string]int{"2026-11-01": 3},
		completedDaily:   map[string]int{"2026-11-02": 2},
		failedDaily:      map[string]int{"2026-11-04": 1},
		recentScans:      []*model.Scan{{ID: "scan-1"}},
	}
	svc := NewDashboardService(store)
	svc.now = func() time.Time { return time.Date(2026, 11, 4, 15, 30, 0, 0, time.FixedZone("test", 8*60*60)) }

	overview, err := svc.Overview(context.Background(), "project-1", 0)
	require.NoError(t, err)
	require.Equal(t, 7, overview.Days)
	require.Equal(t, "project-1", overview.ProjectID)
	require.Equal(t, "project-1", store.projectID)
	require.Equal(t, 5, store.technologyLimit)
	require.Equal(t, dashboardServiceDay("2026-10-29"), store.since)
	require.Equal(t, dashboardServiceDay("2026-11-05"), store.before)
	require.Equal(t, model.ScanQuery{ProjectID: "project-1", Limit: DashboardRecentScanLimit}, store.scanQuery)
	require.Equal(t, overview.AssetCounts["domain"], 2)
	require.Equal(t, 2, overview.ScanStatusCounts["running"])
	require.Zero(t, overview.ScanStatusCounts["failed"])
	require.Equal(t, 3, overview.SeverityCounts["high"])
	require.Zero(t, overview.SeverityCounts["critical"])

	require.Len(t, overview.AssetTrend, 7)
	require.Equal(t, "2026-10-29", overview.AssetTrend[0].Date)
	require.Zero(t, overview.AssetTrend[0].Count)
	require.Equal(t, "2026-11-04", overview.AssetTrend[6].Date)
	require.Equal(t, 4, overview.AssetTrend[3].Count)
	require.Equal(t, 2, overview.AssetTrend[3].VulnerabilityCount)
	require.Len(t, overview.ScanTrend, 7)
	require.Equal(t, 3, overview.ScanTrend[3].Created)
	require.Equal(t, 2, overview.ScanTrend[4].Completed)
	require.Equal(t, 1, overview.ScanTrend[6].Failed)
	require.Equal(t, []DashboardTechnologyCount{
		{Name: "nginx", Value: 8}, {Name: "react", Value: 8}, {Name: "apache", Value: 5},
		{Name: "vue", Value: 3}, {Name: "jquery", Value: 2},
	}, overview.TechnologyTop5)
	require.Len(t, overview.RecentScans, 1)
}

func TestDashboardOverviewSupportsThirtyDaysAndRejectsOtherRanges(t *testing.T) {
	store := &fakeDashboardStore{}
	svc := NewDashboardService(store)
	svc.now = func() time.Time { return dashboardServiceDay("2026-11-04") }

	overview, err := svc.Overview(context.Background(), "", 30)
	require.NoError(t, err)
	require.Len(t, overview.AssetTrend, 30)
	require.Len(t, overview.ScanTrend, 30)
	require.Equal(t, "2026-10-06", overview.AssetTrend[0].Date)
	require.NotNil(t, overview.AssetCounts)
	require.NotNil(t, overview.ScanStatusCounts)
	require.NotNil(t, overview.SeverityCounts)
	require.NotNil(t, overview.RecentScans)

	_, err = svc.Overview(context.Background(), "", 14)
	require.Error(t, err)
	require.True(t, contract.IsValidation(err))
}

func TestDashboardEventsNormalizeLimitsAndPreservePayload(t *testing.T) {
	payload := map[string]any{"token": "untouched", "nested": map[string]any{"value": "raw"}}
	store := &fakeDashboardStore{events: []*model.ScanEvent{{Seq: 9, Payload: payload}}}
	svc := NewDashboardService(store)

	recent, err := svc.RecentEvents(context.Background(), 100, 0, "scan_failed")
	require.NoError(t, err)
	require.Equal(t, int64(100), store.beforeSeq)
	require.Equal(t, DashboardEventDefaultLimit, store.eventLimit)
	require.Equal(t, "scan_failed", store.eventType)
	require.Equal(t, "untouched", recent[0].Payload["token"])

	_, err = svc.LatestEvents(context.Background(), 8, 1000, "asset_discovered")
	require.NoError(t, err)
	require.Equal(t, int64(8), store.sinceSeq)
	require.Equal(t, DashboardEventMaxLimit, store.eventLimit)
	require.Equal(t, "asset_discovered", store.eventType)
}

func dashboardServiceDay(value string) time.Time {
	day, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return day
}
