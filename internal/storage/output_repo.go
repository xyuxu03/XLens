package storage

import (
	"context"
	"database/sql"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// OutputRepo persists stage output records and materialization cursors.
type OutputRepo struct {
	db *sql.DB
}

func NewOutputRepo(db *sql.DB) *OutputRepo { return &OutputRepo{db: db} }

func (r *OutputRepo) AppendStageOutput(ctx context.Context, o *model.StageOutput) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
INSERT INTO stage_output (stage_id, scan_id, record, created_at)
VALUES (?, ?, ?, ?)`,
		o.StageID, o.ScanID, rawJSON(o.Record), formatTime(o.CreatedAt))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *OutputRepo) ListStageOutputs(ctx context.Context, stageID string, sinceSeq int64, limit int) ([]*model.StageOutput, error) {
	sqlStr := `SELECT seq, stage_id, scan_id, record, created_at FROM stage_output
WHERE stage_id = ? AND seq > ? ORDER BY seq`
	args := []any{stageID, sinceSeq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT ?"
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row *sql.Rows) (*model.StageOutput, error) {
		var o model.StageOutput
		var rec, createdRaw []byte
		if err := row.Scan(&o.Seq, &o.StageID, &o.ScanID, &rec, &createdRaw); err != nil {
			return nil, err
		}
		o.Record = rec
		o.CreatedAt = parseTime(createdRaw)
		return &o, nil
	})
}

// GetStageCursor returns the last materialized seq, or 0 when absent.
func (r *OutputRepo) GetStageCursor(ctx context.Context, stageID, source string) (int64, error) {
	var seq int64
	err := r.db.QueryRowContext(ctx, `SELECT last_seq FROM stage_cursor WHERE stage_id = ? AND source = ?`, stageID, source).Scan(&seq)
	if err != nil {
		if isNoRows(err) {
			return 0, nil
		}
		return 0, err
	}
	return seq, nil
}

func (r *OutputRepo) SetStageCursor(ctx context.Context, stageID, source string, seq int64) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO stage_cursor (stage_id, source, last_seq) VALUES (?, ?, ?)
ON CONFLICT (stage_id, source) DO UPDATE SET last_seq = excluded.last_seq`,
		stageID, source, seq)
	return err
}
