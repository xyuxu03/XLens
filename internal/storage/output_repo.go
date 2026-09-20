package storage

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// OutputRepo persists stage output records and materialization cursors.
type OutputRepo struct {
	db *pgxpool.Pool
}

func NewOutputRepo(db *pgxpool.Pool) *OutputRepo { return &OutputRepo{db: db} }

func (r *OutputRepo) AppendStageOutput(ctx context.Context, o *model.StageOutput) (int64, error) {
	var seq int64
	err := r.db.QueryRow(ctx, `
INSERT INTO stage_output (stage_id, scan_id, record, created_at)
VALUES ($1, $2, $3, $4) RETURNING seq`,
		o.StageID, o.ScanID, rawJSON(o.Record), o.CreatedAt).Scan(&seq)
	if err != nil {
		return 0, err
	}
	return seq, nil
}

func (r *OutputRepo) ListStageOutputs(ctx context.Context, stageID string, sinceSeq int64, limit int) ([]*model.StageOutput, error) {
	sqlStr := `SELECT seq, stage_id, scan_id, record, created_at FROM stage_output
WHERE stage_id = $1 AND seq > $2 ORDER BY seq`
	args := []any{stageID, sinceSeq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $3"
	}
	rows, err := r.db.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*model.StageOutput, error) {
		var o model.StageOutput
		var rec []byte
		if err := row.Scan(&o.Seq, &o.StageID, &o.ScanID, &rec, &o.CreatedAt); err != nil {
			return nil, err
		}
		o.Record = rec
		return &o, nil
	})
}

// GetStageCursor returns the last materialized seq, or 0 when absent.
func (r *OutputRepo) GetStageCursor(ctx context.Context, stageID, source string) (int64, error) {
	var seq int64
	err := r.db.QueryRow(ctx, `SELECT last_seq FROM stage_cursor WHERE stage_id = $1 AND source = $2`, stageID, source).Scan(&seq)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	return seq, nil
}

func (r *OutputRepo) SetStageCursor(ctx context.Context, stageID, source string, seq int64) error {
	_, err := r.db.Exec(ctx, `
INSERT INTO stage_cursor (stage_id, source, last_seq) VALUES ($1, $2, $3)
ON CONFLICT (stage_id, source) DO UPDATE SET last_seq = EXCLUDED.last_seq`,
		stageID, source, seq)
	return err
}
