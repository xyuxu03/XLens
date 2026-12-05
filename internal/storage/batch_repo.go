package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// BatchRepo persists multi-target batch headers. Child scan membership lives
// on scan.batch_id (one source of truth; no join table).
type BatchRepo struct {
	db *sql.DB
}

func NewBatchRepo(db *sql.DB) *BatchRepo { return &BatchRepo{db: db} }

func (r *BatchRepo) CreateBatch(ctx context.Context, b *model.Batch) error {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	res, err := r.db.ExecContext(ctx, `
INSERT INTO scan_batch (id, seq, project_id, name, strategy, preset, params_json, override_json, status, target_count, created_at, finished_at)
VALUES ($1, nextval('scan_batch_seq_num'), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		b.ID, b.ProjectID, b.Name, b.Strategy, b.Preset, rawJSON(b.Params), rawJSON(b.Override),
		string(b.Status), b.TargetCount, formatTime(b.CreatedAt), nullableTime(b.FinishedAt))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrConflict
	}
	_ = r.db.QueryRowContext(ctx, `SELECT seq FROM scan_batch WHERE id = $1`, b.ID).Scan(&b.Seq)
	return nil
}

const batchSelect = `SELECT id, seq, project_id, name, strategy, preset, params_json, override_json, status, target_count, created_at, finished_at FROM scan_batch`

func scanBatch(row *sql.Rows) (*model.Batch, error) {
	var b model.Batch
	var params, override, created []byte
	var finished sql.NullString
	if err := row.Scan(&b.ID, &b.Seq, &b.ProjectID, &b.Name, &b.Strategy, &b.Preset, &params, &override,
		&b.Status, &b.TargetCount, &created, &finished); err != nil {
		return nil, err
	}
	b.Params = json.RawMessage(params)
	b.Override = json.RawMessage(override)
	b.CreatedAt = parseTime(created)
	b.FinishedAt = scanTimePtr(finished)
	return &b, nil
}

func (r *BatchRepo) GetBatch(ctx context.Context, id string) (*model.Batch, error) {
	rows, err := r.db.QueryContext(ctx, batchSelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	batches, err := collect(rows, scanBatch)
	if err != nil {
		return nil, err
	}
	if len(batches) == 0 {
		return nil, model.ErrNotFound
	}
	return batches[0], nil
}

func (r *BatchRepo) GetBatchBySeq(ctx context.Context, seq int) (*model.Batch, error) {
	rows, err := r.db.QueryContext(ctx, batchSelect+" WHERE seq = $1", seq)
	if err != nil {
		return nil, err
	}
	batches, err := collect(rows, scanBatch)
	if err != nil {
		return nil, err
	}
	if len(batches) == 0 {
		return nil, model.ErrNotFound
	}
	return batches[0], nil
}

func (r *BatchRepo) ListBatches(ctx context.Context, projectID string, limit, offset int) ([]*model.Batch, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	query := batchSelect
	args := []any{}
	if projectID != "" {
		query += " WHERE project_id = $1"
		args = append(args, projectID)
	}
	args = append(args, limit, offset)
	query += " ORDER BY seq DESC LIMIT $" + itoa(len(args)-1) + " OFFSET $" + itoa(len(args))
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanBatch)
}

func (r *BatchRepo) UpdateBatchStatus(ctx context.Context, id string, status model.BatchStatus, finishedAt *time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE scan_batch SET status = $1, finished_at = $2 WHERE id = $3`,
		string(status), nullableTime(finishedAt), id)
	return err
}
