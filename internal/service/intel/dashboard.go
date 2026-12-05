package intel

import (
	"context"
	"sort"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
)

const (
	// DashboardRecentScanLimit keeps the overview compact while all totals are
	// calculated independently by the database over the complete data set.
	DashboardRecentScanLimit = 8
	// DashboardEventDefaultLimit is used when the caller omits limit.
	DashboardEventDefaultLimit = 20
	// DashboardEventMaxLimit bounds both incremental and backwards event reads.
	DashboardEventMaxLimit = 200
)

// DashboardTechnologyCount is one technology/asset tally. The overview keeps
// only the five largest entries, ordered by value descending then name.
type DashboardTechnologyCount struct {
	Name  string `json:"name"`
	Value int    `json:"value"`
}

// DashboardAssetTrendPoint contains newly discovered assets for one UTC day.
// VulnerabilityCount supports the companion risk line without deriving risk
// metrics from a paginated asset response.
type DashboardAssetTrendPoint struct {
	Date               string `json:"date"`
	Count              int    `json:"count"`
	VulnerabilityCount int    `json:"vulnerability_count"`
}

// DashboardScanTrendPoint contains scan activity for one UTC day. Completed
// and failed are grouped by finished_at; created is grouped by created_at.
type DashboardScanTrendPoint struct {
	Date      string `json:"date"`
	Created   int    `json:"created"`
	Completed int    `json:"completed"`
	Failed    int    `json:"failed"`
}

// DashboardOverview is the complete dashboard read model. Counts are global
// (or project-scoped), never counts of recent_scans or another current page.
type DashboardOverview struct {
	ProjectID        string                     `json:"project_id,omitempty"`
	Days             int                        `json:"days"`
	AssetCounts      map[string]int             `json:"asset_counts"`
	ScanStatusCounts map[string]int             `json:"scan_status_counts"`
	SeverityCounts   map[string]int             `json:"severity_counts"`
	TechnologyTop5   []DashboardTechnologyCount `json:"technology_top5"`
	AssetTrend       []DashboardAssetTrendPoint `json:"asset_trend"`
	ScanTrend        []DashboardScanTrendPoint  `json:"scan_trend"`
	RecentScans      []*model.Scan              `json:"recent_scans"`
}

// DashboardRepository provides database-backed aggregate primitives. Dates in
// returned maps are YYYY-MM-DD UTC days; the service fills missing days.
type DashboardRepository interface {
	DashboardAssetCounts(ctx context.Context, projectID string) (map[string]int, error)
	DashboardScanStatusCounts(ctx context.Context, projectID string) (map[string]int, error)
	DashboardSeverityCounts(ctx context.Context, projectID string) (map[string]int, error)
	DashboardTechnologyTop(ctx context.Context, projectID string, limit int) (map[string]int, error)
	DashboardAssetDailyCounts(ctx context.Context, projectID string, since, before time.Time) (assets, vulnerabilities map[string]int, err error)
	DashboardScanDailyCounts(ctx context.Context, projectID string, since, before time.Time) (created, completed, failed map[string]int, err error)
	ListScans(ctx context.Context, q model.ScanQuery) ([]*model.Scan, error)
}

// DashboardEventRepository reads the global scan_event feed in both cursor
// directions. Payloads are returned untouched; API viewers own authorization
// and role-specific redaction.
type DashboardEventRepository interface {
	RecentEvents(ctx context.Context, beforeSeq int64, limit int, eventType string) ([]*model.ScanEvent, error)
	LatestEvents(ctx context.Context, sinceSeq int64, limit int, eventType string) ([]*model.ScanEvent, error)
}

// DashboardStore is the persistence surface required by DashboardService.
type DashboardStore interface {
	DashboardRepository
	DashboardEventRepository
}

// DashboardService assembles full-data metrics and dense daily trends.
type DashboardService struct {
	store DashboardStore
	now   func() time.Time
}

func NewDashboardService(store DashboardStore) *DashboardService {
	return &DashboardService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

// Overview returns metrics for the trailing 7- or 30-day UTC calendar window,
// including today. A zero days value selects seven days.
func (s *DashboardService) Overview(ctx context.Context, projectID string, days int) (*DashboardOverview, error) {
	if days == 0 {
		days = 7
	}
	if days != 7 && days != 30 {
		return nil, contract.Invalid("dashboard days must be 7 or 30")
	}

	now := s.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	since := today.AddDate(0, 0, -(days - 1))
	before := today.AddDate(0, 0, 1)

	assetCounts, err := s.store.DashboardAssetCounts(ctx, projectID)
	if err != nil {
		return nil, err
	}
	scanStatusCounts, err := s.store.DashboardScanStatusCounts(ctx, projectID)
	if err != nil {
		return nil, err
	}
	severityCounts, err := s.store.DashboardSeverityCounts(ctx, projectID)
	if err != nil {
		return nil, err
	}
	technologyCounts, err := s.store.DashboardTechnologyTop(ctx, projectID, 5)
	if err != nil {
		return nil, err
	}
	assetDaily, vulnerabilityDaily, err := s.store.DashboardAssetDailyCounts(ctx, projectID, since, before)
	if err != nil {
		return nil, err
	}
	createdDaily, completedDaily, failedDaily, err := s.store.DashboardScanDailyCounts(ctx, projectID, since, before)
	if err != nil {
		return nil, err
	}
	recentScans, err := s.store.ListScans(ctx, model.ScanQuery{ProjectID: projectID, Limit: DashboardRecentScanLimit})
	if err != nil {
		return nil, err
	}

	out := &DashboardOverview{
		ProjectID:        projectID,
		Days:             days,
		AssetCounts:      nonNilCounts(assetCounts),
		ScanStatusCounts: nonNilCounts(scanStatusCounts),
		SeverityCounts:   nonNilCounts(severityCounts),
		TechnologyTop5:   make([]DashboardTechnologyCount, 0, len(technologyCounts)),
		AssetTrend:       make([]DashboardAssetTrendPoint, 0, days),
		ScanTrend:        make([]DashboardScanTrendPoint, 0, days),
		RecentScans:      recentScans,
	}
	for _, status := range []model.ScanStatus{
		model.ScanPending, model.ScanRunning, model.ScanPausing, model.ScanPaused,
		model.ScanCancelling, model.ScanCompleted, model.ScanFailed, model.ScanCancelled,
	} {
		if _, ok := out.ScanStatusCounts[string(status)]; !ok {
			out.ScanStatusCounts[string(status)] = 0
		}
	}
	for _, severity := range []string{"critical", "high", "medium", "low", "info"} {
		if _, ok := out.SeverityCounts[severity]; !ok {
			out.SeverityCounts[severity] = 0
		}
	}
	for name, value := range technologyCounts {
		out.TechnologyTop5 = append(out.TechnologyTop5, DashboardTechnologyCount{Name: name, Value: value})
	}
	sort.Slice(out.TechnologyTop5, func(i, j int) bool {
		if out.TechnologyTop5[i].Value != out.TechnologyTop5[j].Value {
			return out.TechnologyTop5[i].Value > out.TechnologyTop5[j].Value
		}
		return out.TechnologyTop5[i].Name < out.TechnologyTop5[j].Name
	})
	if len(out.TechnologyTop5) > 5 {
		out.TechnologyTop5 = out.TechnologyTop5[:5]
	}
	for day := since; day.Before(before); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		out.AssetTrend = append(out.AssetTrend, DashboardAssetTrendPoint{
			Date: key, Count: assetDaily[key], VulnerabilityCount: vulnerabilityDaily[key],
		})
		out.ScanTrend = append(out.ScanTrend, DashboardScanTrendPoint{
			Date: key, Created: createdDaily[key], Completed: completedDaily[key], Failed: failedDaily[key],
		})
	}
	if out.RecentScans == nil {
		out.RecentScans = []*model.Scan{}
	}
	return out, nil
}

// RecentEvents returns newest-first events strictly before beforeSeq. A zero
// beforeSeq starts at the newest event. eventType is an optional exact filter.
func (s *DashboardService) RecentEvents(ctx context.Context, beforeSeq int64, limit int, eventType string) ([]*model.ScanEvent, error) {
	return s.store.RecentEvents(ctx, beforeSeq, dashboardEventLimit(limit), eventType)
}

// LatestEvents returns oldest-first events strictly after sinceSeq, suitable
// for incremental polling. eventType is an optional exact filter.
func (s *DashboardService) LatestEvents(ctx context.Context, sinceSeq int64, limit int, eventType string) ([]*model.ScanEvent, error) {
	return s.store.LatestEvents(ctx, sinceSeq, dashboardEventLimit(limit), eventType)
}

func dashboardEventLimit(limit int) int {
	if limit <= 0 {
		return DashboardEventDefaultLimit
	}
	if limit > DashboardEventMaxLimit {
		return DashboardEventMaxLimit
	}
	return limit
}

func nonNilCounts(counts map[string]int) map[string]int {
	if counts == nil {
		return map[string]int{}
	}
	return counts
}
