package storage

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// TargetRepo persists target sets and their targets.
type TargetRepo struct {
	db *pgxpool.Pool
}

func NewTargetRepo(db *pgxpool.Pool) *TargetRepo { return &TargetRepo{db: db} }

func (r *TargetRepo) CreateTargetSet(ctx context.Context, ts *model.TargetSet, targets []*model.Target) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
INSERT INTO target_set (id, project_id, name, origin, count, by_type, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		ts.ID, ts.ProjectID, ts.Name, ts.Origin, ts.Count, mustJSON(ts.ByType), ts.CreatedAt); err != nil {
		return err
	}
	if err := copyTargets(ctx, tx, targets); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func copyTargets(ctx context.Context, tx pgx.Tx, targets []*model.Target) error {
	if len(targets) == 0 {
		return nil
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"target"},
		[]string{"id", "target_set_id", "seq", "type", "value", "state", "expanded_from"},
		pgx.CopyFromSlice(len(targets), func(i int) ([]any, error) {
			t := targets[i]
			return []any{t.ID, t.TargetSetID, t.Seq, string(t.Type), t.Value, t.State, t.ExpandedFrom}, nil
		}))
	return err
}

func (r *TargetRepo) AppendTargets(ctx context.Context, targetSetID string, targets []*model.Target) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := copyTargets(ctx, tx, targets); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE target_set SET count = (SELECT count(*) FROM target WHERE target_set_id = $1) WHERE id = $1`, targetSetID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const targetSetSelect = `SELECT id, project_id, name, origin, count, by_type, created_at FROM target_set`

func scanTargetSet(row pgx.CollectableRow) (*model.TargetSet, error) {
	var ts model.TargetSet
	var byTypeRaw []byte
	if err := row.Scan(&ts.ID, &ts.ProjectID, &ts.Name, &ts.Origin, &ts.Count, &byTypeRaw, &ts.CreatedAt); err != nil {
		return nil, err
	}
	ts.ByType = map[string]int{}
	_ = unmarshalInto(byTypeRaw, &ts.ByType)
	return &ts, nil
}

func (r *TargetRepo) GetTargetSet(ctx context.Context, id string) (*model.TargetSet, error) {
	rows, err := r.db.Query(ctx, targetSetSelect+" WHERE id = $1", id)
	if err != nil {
		return nil, err
	}
	ts, err := pgx.CollectOneRow(rows, scanTargetSet)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	return ts, nil
}

func (r *TargetRepo) ListTargetSets(ctx context.Context, projectID string, limit int) ([]*model.TargetSet, error) {
	sqlStr := targetSetSelect
	var args []any
	if projectID != "" {
		args = append(args, projectID)
		sqlStr += " WHERE project_id = $1"
	}
	sqlStr += " ORDER BY created_at DESC"
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $" + itoa(len(args))
	}
	rows, err := r.db.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanTargetSet)
}

const targetSelect = `SELECT id, target_set_id, seq, type, value, state, expanded_from FROM target`

func scanTarget(row pgx.CollectableRow) (*model.Target, error) {
	var t model.Target
	var typ string
	if err := row.Scan(&t.ID, &t.TargetSetID, &t.Seq, &typ, &t.Value, &t.State, &t.ExpandedFrom); err != nil {
		return nil, err
	}
	t.Type = model.TargetType(typ)
	return &t, nil
}

func (r *TargetRepo) ListTargets(ctx context.Context, targetSetID string, fromSeq int64, limit int) ([]*model.Target, error) {
	sqlStr := targetSelect + " WHERE target_set_id = $1 AND seq > $2 ORDER BY seq"
	args := []any{targetSetID, fromSeq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $3"
	}
	rows, err := r.db.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanTarget)
}

func (r *TargetRepo) CountTargetsByType(ctx context.Context, targetSetID string) (map[model.TargetType]int, error) {
	rows, err := r.db.Query(ctx, `SELECT type, count(*) FROM target WHERE target_set_id = $1 GROUP BY type`, targetSetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[model.TargetType]int{}
	for rows.Next() {
		var typ string
		var n int
		if err := rows.Scan(&typ, &n); err != nil {
			return nil, err
		}
		out[model.TargetType(typ)] = n
	}
	return out, rows.Err()
}

func (r *TargetRepo) UpdateTargetState(ctx context.Context, id, state string) error {
	tag, err := r.db.Exec(ctx, `UPDATE target SET state = $2 WHERE id = $1`, id, state)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return model.ErrNotFound
	}
	return nil
}
