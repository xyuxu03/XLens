package storage

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// OutputRepo persists stage output records and materialization cursors.
type OutputRepo struct {
	db *sql.DB
}

func NewOutputRepo(db *sql.DB) *OutputRepo { return &OutputRepo{db: db} }

// AppendStageOutputs persists a batch in one immediate transaction. New
// producer records carry (job_id, producer_seq), making retries idempotent
// even when a crash forces a new attempt after a partial flush. The lease check rejects a stale worker even if it ignores
// cancellation and tries to flush after another attempt has taken over.
func (r *OutputRepo) AppendStageOutputs(ctx context.Context, batch []*model.StageOutput) (int64, error) {
	if len(batch) == 0 {
		return 0, nil
	}
	var last int64
	err := withTx(ctx, r.db, func(conn *sql.Tx) error {
		validated := map[string]bool{}
		stmt, err := conn.PrepareContext(ctx, `
INSERT INTO stage_output (stage_id, scan_id, job_id, attempt, producer_seq, record, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT(job_id, producer_seq) WHERE job_id <> '' DO NOTHING`)
		if err != nil {
			return err
		}
		defer func() { _ = stmt.Close() }()
		for _, o := range batch {
			if o.JobID != "" {
				if !validated[o.JobID] {
					if err := validateOutputProducer(ctx, conn, o); err != nil {
						return err
					}
					validated[o.JobID] = true
				}
			}
			if _, err := stmt.ExecContext(ctx, o.StageID, o.ScanID, o.JobID, o.Attempt, o.ProducerSeq, rawJSON(o.Record), formatTime(o.CreatedAt)); err != nil {
				return err
			}
		}
		return conn.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM stage_output WHERE stage_id = $1`, batch[len(batch)-1].StageID).Scan(&last)
	})
	return last, err
}

func validateOutputProducer(ctx context.Context, conn *sql.Tx, o *model.StageOutput) error {
	var token, status string
	var attempt int
	var expires sql.NullTime
	err := conn.QueryRowContext(ctx, `SELECT lease_token, status, attempt, lease_expires_at FROM job WHERE id = $1`, o.JobID).
		Scan(&token, &status, &attempt, &expires)
	if err != nil {
		return fmt.Errorf("validate output producer: %w", err)
	}
	if token == "" || token != o.LeaseToken || attempt != o.Attempt ||
		(status != string(model.JobLeased) && status != string(model.JobRunning)) ||
		!expires.Valid || expires.Time.Before(nowUTC()) {
		return model.ErrLeaseLost
	}
	return nil
}

func (r *OutputRepo) AppendStageOutput(ctx context.Context, o *model.StageOutput) (int64, error) {
	return r.AppendStageOutputs(ctx, []*model.StageOutput{o})
}

func (r *OutputRepo) ListStageOutputs(ctx context.Context, stageID string, sinceSeq int64, limit int) ([]*model.StageOutput, error) {
	sqlStr := `SELECT seq, stage_id, scan_id, job_id, attempt, producer_seq, record, created_at FROM stage_output
WHERE stage_id = $1 AND seq > $2 ORDER BY seq`
	args := []any{stageID, sinceSeq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $" + itoa(len(args))
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row *sql.Rows) (*model.StageOutput, error) {
		var o model.StageOutput
		var rec, createdRaw []byte
		if err := row.Scan(&o.Seq, &o.StageID, &o.ScanID, &o.JobID, &o.Attempt, &o.ProducerSeq, &rec, &createdRaw); err != nil {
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
	err := r.db.QueryRowContext(ctx, `SELECT last_seq FROM stage_cursor WHERE stage_id = $1 AND source = $2`, stageID, source).Scan(&seq)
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
INSERT INTO stage_cursor (stage_id, source, last_seq) VALUES ($1, $2, $3)
ON CONFLICT (stage_id, source) DO UPDATE SET last_seq = excluded.last_seq`,
		stageID, source, seq)
	return err
}
