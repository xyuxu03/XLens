package storage

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ChangeRepo persists monitor diffs.
type ChangeRepo struct {
	db *sql.DB
}

func NewChangeRepo(db *sql.DB) *ChangeRepo { return &ChangeRepo{db: db} }

func (r *ChangeRepo) UpsertAssetChanges(ctx context.Context, changes []*model.AssetChange) (int, error) {
	created := 0
	for _, c := range changes {
		diffRaw, _ := json.Marshal(c.Diff)
		res, err := r.db.ExecContext(ctx, `
INSERT INTO asset_change (id, project_id, schedule_id, scan_id, asset_type, asset_key, change_type, diff_json, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT DO NOTHING`,
			c.ID, c.ProjectID, c.ScheduleID, c.ScanID, string(c.AssetType), c.AssetKey,
			string(c.ChangeType), string(diffRaw), formatTime(c.CreatedAt))
		if err != nil {
			return created, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			created++
		}
	}
	return created, nil
}

const changeSelect = `SELECT id, project_id, schedule_id, scan_id, asset_type, asset_key, change_type, diff_json, created_at FROM asset_change`

func scanChange(row *sql.Rows) (*model.AssetChange, error) {
	var c model.AssetChange
	var diffRaw, created []byte
	if err := row.Scan(&c.ID, &c.ProjectID, &c.ScheduleID, &c.ScanID, &c.AssetType, &c.AssetKey, &c.ChangeType, &diffRaw, &created); err != nil {
		return nil, err
	}
	if len(diffRaw) > 0 {
		_ = json.Unmarshal(diffRaw, &c.Diff)
	}
	c.CreatedAt = parseTime(created)
	return &c, nil
}

func (r *ChangeRepo) ListAssetChanges(ctx context.Context, scheduleID string, limit int) ([]*model.AssetChange, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := r.db.QueryContext(ctx, changeSelect+` WHERE schedule_id = $1 ORDER BY created_at DESC LIMIT $2`, scheduleID, limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanChange)
}
