package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// DashboardRepo executes full-data SQLite aggregates for the dashboard. None
// of these queries depends on an asset or scan list page size.
type DashboardRepo struct {
	db *sql.DB
}

func NewDashboardRepo(db *sql.DB) *DashboardRepo { return &DashboardRepo{db: db} }

const dashboardNotSuppressed = `NOT EXISTS (
	SELECT 1 FROM finding_suppression fs
	WHERE fs.enabled = 1
	  AND (fs.project_id = '' OR fs.project_id = asset.project_id)
	  AND fs.template_id = json_extract(asset.attrs, '$.template_id')
	  AND (fs.matcher = '' OR fs.matcher = json_extract(asset.attrs, '$.matcher'))
	  AND (fs.target = '' OR instr(asset.value, fs.target) > 0
	       OR instr(COALESCE(json_extract(asset.attrs, '$.matched_url'), ''), fs.target) > 0)
)`

func (r *DashboardRepo) DashboardAssetCounts(ctx context.Context, projectID string) (map[string]int, error) {
	sqlStr := `SELECT type, count(*) FROM asset WHERE ` + dashboardNotSuppressed
	args := []any{}
	if projectID != "" {
		sqlStr += ` AND project_id = ?`
		args = append(args, projectID)
	}
	sqlStr += ` GROUP BY type`
	return r.countMap(ctx, sqlStr, args...)
}

func (r *DashboardRepo) DashboardScanStatusCounts(ctx context.Context, projectID string) (map[string]int, error) {
	sqlStr := `SELECT status, count(*) FROM scan`
	args := []any{}
	if projectID != "" {
		sqlStr += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	sqlStr += ` GROUP BY status`
	return r.countMap(ctx, sqlStr, args...)
}

func (r *DashboardRepo) DashboardSeverityCounts(ctx context.Context, projectID string) (map[string]int, error) {
	sqlStr := `SELECT COALESCE(NULLIF(lower(trim(CAST(json_extract(attrs, '$.severity') AS TEXT))), ''), 'unknown'), count(*)
FROM asset WHERE type = 'vulnerability' AND ` + dashboardNotSuppressed
	args := []any{}
	if projectID != "" {
		sqlStr += ` AND project_id = ?`
		args = append(args, projectID)
	}
	sqlStr += ` GROUP BY 1`
	return r.countMap(ctx, sqlStr, args...)
}

func (r *DashboardRepo) DashboardTechnologyTop(ctx context.Context, projectID string, limit int) (map[string]int, error) {
	if limit <= 0 {
		limit = 5
	}
	if limit > 100 {
		limit = 100
	}
	sqlStr := `SELECT value, count(*) FROM asset WHERE type = 'technology'`
	args := []any{}
	if projectID != "" {
		sqlStr += ` AND project_id = ?`
		args = append(args, projectID)
	}
	sqlStr += ` GROUP BY value ORDER BY count(*) DESC, value ASC LIMIT ?`
	args = append(args, limit)
	return r.countMap(ctx, sqlStr, args...)
}

// DashboardAssetDailyCounts aggregates new assets and the vulnerability subset
// in one pass. The window is [since, before), normally UTC calendar midnights.
func (r *DashboardRepo) DashboardAssetDailyCounts(ctx context.Context, projectID string, since, before time.Time) (map[string]int, map[string]int, error) {
	sqlStr := `SELECT date(first_seen), count(*),
       sum(CASE WHEN type = 'vulnerability' THEN 1 ELSE 0 END)
FROM asset WHERE first_seen >= ? AND first_seen < ? AND ` + dashboardNotSuppressed
	args := []any{formatTime(since), formatTime(before)}
	if projectID != "" {
		sqlStr += ` AND project_id = ?`
		args = append(args, projectID)
	}
	sqlStr += ` GROUP BY date(first_seen)`
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	assets := map[string]int{}
	vulnerabilities := map[string]int{}
	for rows.Next() {
		var day string
		var assetCount, vulnerabilityCount int
		if err := rows.Scan(&day, &assetCount, &vulnerabilityCount); err != nil {
			return nil, nil, err
		}
		assets[day] = assetCount
		vulnerabilities[day] = vulnerabilityCount
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return assets, vulnerabilities, nil
}

// DashboardScanDailyCounts aggregates independent created/completed/failed
// timelines. Terminal events use finished_at and their current terminal status,
// so a scan created on one day and finished on another appears on both days.
func (r *DashboardRepo) DashboardScanDailyCounts(ctx context.Context, projectID string, since, before time.Time) (map[string]int, map[string]int, map[string]int, error) {
	created, err := r.dashboardScanDailyMetric(ctx, projectID, "created", since, before)
	if err != nil {
		return nil, nil, nil, err
	}
	completed, err := r.dashboardScanDailyMetric(ctx, projectID, "completed", since, before)
	if err != nil {
		return nil, nil, nil, err
	}
	failed, err := r.dashboardScanDailyMetric(ctx, projectID, "failed", since, before)
	if err != nil {
		return nil, nil, nil, err
	}
	return created, completed, failed, nil
}

func (r *DashboardRepo) dashboardScanDailyMetric(ctx context.Context, projectID, metric string, since, before time.Time) (map[string]int, error) {
	var sqlStr string
	args := []any{}
	switch metric {
	case "created":
		sqlStr = `SELECT date(created_at), count(*) FROM scan WHERE created_at >= ? AND created_at < ?`
		args = append(args, formatTime(since), formatTime(before))
	case "completed", "failed":
		sqlStr = `SELECT date(finished_at), count(*) FROM scan WHERE status = ? AND finished_at >= ? AND finished_at < ?`
		args = append(args, metric, formatTime(since), formatTime(before))
	default:
		return nil, fmt.Errorf("unknown dashboard scan metric %q", metric)
	}
	if projectID != "" {
		sqlStr += ` AND project_id = ?`
		args = append(args, projectID)
	}
	if metric == "created" {
		sqlStr += ` GROUP BY date(created_at)`
	} else {
		sqlStr += ` GROUP BY date(finished_at)`
	}
	return r.countMap(ctx, sqlStr, args...)
}

func (r *DashboardRepo) countMap(ctx context.Context, sqlStr string, args ...any) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var key string
		var count int
		if err := rows.Scan(&key, &count); err != nil {
			return nil, err
		}
		out[key] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
