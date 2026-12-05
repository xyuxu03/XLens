package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// DashboardRepo executes full-data PostgreSQL aggregates for the dashboard. None
// of these queries depends on an asset or scan list page size.
type DashboardRepo struct {
	db *sql.DB
}

func NewDashboardRepo(db *sql.DB) *DashboardRepo { return &DashboardRepo{db: db} }

const dashboardNotSuppressed = `NOT EXISTS (
	SELECT 1 FROM finding_suppression fs
	WHERE fs.enabled = TRUE
	  AND (fs.project_id = '' OR fs.project_id = asset.project_id)
	  AND fs.template_id = asset.attrs->>'template_id'
	  AND (fs.matcher = '' OR fs.matcher = asset.attrs->>'matcher')
	  AND (fs.target = '' OR strpos(asset.value, fs.target) > 0
	       OR strpos(COALESCE(asset.attrs->>'matched_url', ''), fs.target) > 0)
)`

func (r *DashboardRepo) DashboardAssetCounts(ctx context.Context, projectID string) (map[string]int, error) {
	sqlStr := `SELECT type, count(*) FROM asset WHERE ` + dashboardNotSuppressed
	args := []any{}
	if projectID != "" {
		sqlStr += ` AND project_id = $1`
		args = append(args, projectID)
	}
	sqlStr += ` GROUP BY type`
	return r.countMap(ctx, sqlStr, args...)
}

func (r *DashboardRepo) DashboardScanStatusCounts(ctx context.Context, projectID string) (map[string]int, error) {
	sqlStr := `SELECT status, count(*) FROM scan`
	args := []any{}
	if projectID != "" {
		sqlStr += ` WHERE project_id = $1`
		args = append(args, projectID)
	}
	sqlStr += ` GROUP BY status`
	return r.countMap(ctx, sqlStr, args...)
}

func (r *DashboardRepo) DashboardSeverityCounts(ctx context.Context, projectID string) (map[string]int, error) {
	sqlStr := `SELECT COALESCE(NULLIF(lower(trim(attrs->>'severity')), ''), 'unknown'), count(*)
FROM asset WHERE type = 'vulnerability' AND ` + dashboardNotSuppressed
	args := []any{}
	if projectID != "" {
		sqlStr += ` AND project_id = $1`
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
		args = append(args, projectID)
		sqlStr += ` AND project_id = $` + itoa(len(args))
	}
	args = append(args, limit)
	sqlStr += ` GROUP BY value ORDER BY count(*) DESC, value ASC LIMIT $` + itoa(len(args))
	return r.countMap(ctx, sqlStr, args...)
}

// DashboardAssetDailyCounts aggregates new assets and the vulnerability subset
// in one pass. The window is [since, before), normally UTC calendar midnights.
func (r *DashboardRepo) DashboardAssetDailyCounts(ctx context.Context, projectID string, since, before time.Time) (map[string]int, map[string]int, error) {
	sqlStr := `SELECT to_char(first_seen AT TIME ZONE 'UTC', 'YYYY-MM-DD'), count(*),
       sum(CASE WHEN type = 'vulnerability' THEN 1 ELSE 0 END)
FROM asset WHERE first_seen >= $1 AND first_seen < $2 AND ` + dashboardNotSuppressed
	args := []any{since, before}
	if projectID != "" {
		args = append(args, projectID)
		sqlStr += ` AND project_id = $` + itoa(len(args))
	}
	sqlStr += ` GROUP BY to_char(first_seen AT TIME ZONE 'UTC', 'YYYY-MM-DD')`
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
		sqlStr = `SELECT to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'), count(*) FROM scan WHERE created_at >= $1 AND created_at < $2`
		args = append(args, since, before)
	case "completed", "failed":
		sqlStr = `SELECT to_char(finished_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'), count(*) FROM scan WHERE status = $1 AND finished_at >= $2 AND finished_at < $3`
		args = append(args, metric, since, before)
	default:
		return nil, fmt.Errorf("unknown dashboard scan metric %q", metric)
	}
	if projectID != "" {
		args = append(args, projectID)
		sqlStr += ` AND project_id = $` + itoa(len(args))
	}
	if metric == "created" {
		sqlStr += ` GROUP BY to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD')`
	} else {
		sqlStr += ` GROUP BY to_char(finished_at AT TIME ZONE 'UTC', 'YYYY-MM-DD')`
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
