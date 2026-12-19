package storage

import (
	"context"
	"database/sql"
)

type scanCountQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// ScanCountsByProject returns the number of scans owned by every project in
// one grouped query. Projects without scans are absent from the map; callers
// that render project rows should default missing keys to zero.
func (r *ScanRepo) ScanCountsByProject(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT project_id, count(*) FROM scan GROUP BY project_id`)
	if err != nil {
		return nil, err
	}
	return scanCountMap(rows)
}

// ScanStatusCounts returns scan totals grouped by status, optionally scoped to
// one project. The dashboard and the scan list share this query so both
// surfaces apply the same counting rules.
func (r *ScanRepo) ScanStatusCounts(ctx context.Context, projectID string) (map[string]int, error) {
	return scanStatusCounts(ctx, r.db, projectID)
}

func scanStatusCounts(ctx context.Context, q scanCountQuerier, projectID string) (map[string]int, error) {
	sqlStr := `SELECT status, count(*) FROM scan`
	args := []any{}
	if projectID != "" {
		sqlStr += ` WHERE project_id = $1`
		args = append(args, projectID)
	}
	sqlStr += ` GROUP BY status`
	rows, err := q.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return scanCountMap(rows)
}

func scanCountMap(rows *sql.Rows) (map[string]int, error) {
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
