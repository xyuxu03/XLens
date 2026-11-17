package storage

import (
	"context"
	"database/sql"
	"strings"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// TargetRepo persists target sets and their targets.
type TargetRepo struct {
	db *sql.DB
}

func NewTargetRepo(db *sql.DB) *TargetRepo { return &TargetRepo{db: db} }

func (r *TargetRepo) CreateTargetSet(ctx context.Context, ts *model.TargetSet, targets []*model.Target) error {
	return immediateTx(ctx, r.db, func(conn *sql.Conn) error {
		return insertTargetSet(ctx, conn, ts, targets)
	})
}

// insertTargetSet writes the target set header and its target rows. It takes a
// dbExec so the scan-creation aggregate can call it from inside its own
// transaction.
func insertTargetSet(ctx context.Context, q dbExec, ts *model.TargetSet, targets []*model.Target) error {
	if _, err := q.ExecContext(ctx, `
INSERT INTO target_set (id, project_id, name, origin, count, by_type, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ts.ID, ts.ProjectID, ts.Name, ts.Origin, ts.Count, mustJSON(ts.ByType), formatTime(ts.CreatedAt)); err != nil {
		return err
	}
	return insertTargets(ctx, q, targets)
}

func insertTargets(ctx context.Context, q dbExec, targets []*model.Target) error {
	for _, t := range targets {
		if _, err := q.ExecContext(ctx, `
INSERT INTO target (id, target_set_id, seq, type, value, state, expanded_from)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
			t.ID, t.TargetSetID, t.Seq, string(t.Type), t.Value, t.State, t.ExpandedFrom); err != nil {
			return err
		}
	}
	return nil
}

func (r *TargetRepo) AppendTargets(ctx context.Context, targetSetID string, targets []*model.Target) error {
	return immediateTx(ctx, r.db, func(conn *sql.Conn) error {
		if err := insertTargets(ctx, conn, targets); err != nil {
			return err
		}
		_, err := conn.ExecContext(ctx, `
UPDATE target_set SET count = (SELECT count(*) FROM target WHERE target_set_id = ?) WHERE id = ?`,
			targetSetID, targetSetID)
		return err
	})
}

const targetSetSelect = `SELECT id, project_id, name, origin, count, by_type, created_at FROM target_set`

func scanTargetSet(row *sql.Rows) (*model.TargetSet, error) {
	var ts model.TargetSet
	var byTypeRaw, createdRaw []byte
	if err := row.Scan(&ts.ID, &ts.ProjectID, &ts.Name, &ts.Origin, &ts.Count, &byTypeRaw, &createdRaw); err != nil {
		return nil, err
	}
	ts.ByType = map[string]int{}
	_ = unmarshalInto(byTypeRaw, &ts.ByType)
	ts.CreatedAt = parseTime(createdRaw)
	return &ts, nil
}

func (r *TargetRepo) GetTargetSet(ctx context.Context, id string) (*model.TargetSet, error) {
	rows, err := r.db.QueryContext(ctx, targetSetSelect+" WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	sets, err := collect(rows, scanTargetSet)
	if err != nil {
		return nil, err
	}
	if len(sets) == 0 {
		return nil, model.ErrNotFound
	}
	return sets[0], nil
}

func (r *TargetRepo) ListTargetSets(ctx context.Context, projectID string, limit int) ([]*model.TargetSet, error) {
	sqlStr := targetSetSelect
	var args []any
	if projectID != "" {
		args = append(args, projectID)
		sqlStr += " WHERE project_id = ?"
	}
	sqlStr += " ORDER BY created_at DESC"
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT ?"
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanTargetSet)
}

const targetSelect = `SELECT id, target_set_id, seq, type, value, state, expanded_from FROM target`

func scanTarget(row *sql.Rows) (*model.Target, error) {
	var t model.Target
	var typ string
	if err := row.Scan(&t.ID, &t.TargetSetID, &t.Seq, &typ, &t.Value, &t.State, &t.ExpandedFrom); err != nil {
		return nil, err
	}
	t.Type = model.TargetType(typ)
	return &t, nil
}

func (r *TargetRepo) ListTargets(ctx context.Context, targetSetID string, fromSeq int64, limit int) ([]*model.Target, error) {
	sqlStr := targetSelect + " WHERE target_set_id = ? AND seq > ? ORDER BY seq"
	args := []any{targetSetID, fromSeq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT ?"
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanTarget)
}

func (r *TargetRepo) CountTargetsByType(ctx context.Context, targetSetID string) (map[model.TargetType]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT type, count(*) FROM target WHERE target_set_id = ? GROUP BY type`, targetSetID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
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

func (r *TargetRepo) UpdateTargetSetState(ctx context.Context, targetSetID, state string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE target SET state = ? WHERE target_set_id = ?`, state, targetSetID)
	return err
}

func (r *TargetRepo) UpdateTargetState(ctx context.Context, id, state string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE target SET state = ? WHERE id = ?`, state, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

var _ = strings.TrimSpace
