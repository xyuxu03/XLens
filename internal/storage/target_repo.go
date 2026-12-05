package storage

import (
	"context"
	"database/sql"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// TargetRepo persists target sets and their targets.
type TargetRepo struct {
	db *sql.DB
}

func NewTargetRepo(db *sql.DB) *TargetRepo { return &TargetRepo{db: db} }

func (r *TargetRepo) CreateTargetSet(ctx context.Context, ts *model.TargetSet, targets []*model.Target) error {
	return withTx(ctx, r.db, func(conn *sql.Tx) error {
		return insertTargetSet(ctx, conn, ts, targets)
	})
}

// insertTargetSet writes the target set header and its target rows. It takes a
// dbExec so the scan-creation aggregate can call it from inside its own
// transaction.
func insertTargetSet(ctx context.Context, q dbExec, ts *model.TargetSet, targets []*model.Target) error {
	if _, err := q.ExecContext(ctx, `
INSERT INTO target_set (id, project_id, name, origin, count, by_type, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		ts.ID, ts.ProjectID, ts.Name, ts.Origin, ts.Count, mustJSON(ts.ByType), formatTime(ts.CreatedAt)); err != nil {
		return err
	}
	return insertTargets(ctx, q, targets)
}

func insertTargets(ctx context.Context, q dbExec, targets []*model.Target) error {
	for _, t := range targets {
		if _, err := q.ExecContext(ctx, `
INSERT INTO target (id, target_set_id, seq, type, value, state, expanded_from)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			t.ID, t.TargetSetID, t.Seq, string(t.Type), t.Value, t.State, t.ExpandedFrom); err != nil {
			return err
		}
	}
	return nil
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
	rows, err := r.db.QueryContext(ctx, targetSetSelect+" WHERE id = $1", id)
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
		sqlStr += " WHERE project_id = $1"
	}
	sqlStr += " ORDER BY created_at DESC"
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $" + itoa(len(args))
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
	sqlStr := targetSelect + " WHERE target_set_id = $1 AND seq > $2 ORDER BY seq"
	args := []any{targetSetID, fromSeq}
	if limit > 0 {
		args = append(args, limit)
		sqlStr += " LIMIT $" + itoa(len(args))
	}
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanTarget)
}

// GetTargetSetsByIDs loads several target sets in one bounded query; ids with
// no row are simply absent from the result. It backs the batched scan-list
// decoration: one read for the whole page instead of one GetTargetSet per scan.
func (r *TargetRepo) GetTargetSetsByIDs(ctx context.Context, ids []string) ([]*model.TargetSet, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, targetSetSelect+" WHERE id = ANY($1)", ids)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanTargetSet)
}

// ListTargetValuesBySet returns the first limit target values (by seq) of
// every referenced set in one bounded query — the batched equivalent of
// ListTargets(setID, 0, limit) per scan. The seq > 0 cursor matches that
// per-scan read exactly; sets without targets are absent from the result map.
func (r *TargetRepo) ListTargetValuesBySet(ctx context.Context, setIDs []string, limit int) (map[string][]string, error) {
	out := map[string][]string{}
	if len(setIDs) == 0 {
		return out, nil
	}
	if limit <= 0 {
		limit = 1000
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT target_set_id, value FROM (
	SELECT target_set_id, value, ROW_NUMBER() OVER (PARTITION BY target_set_id ORDER BY seq) AS rn
	FROM target WHERE target_set_id = ANY($1) AND seq > 0
) ranked WHERE rn <= $2
ORDER BY target_set_id, rn`, setIDs, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var setID, value string
		if err := rows.Scan(&setID, &value); err != nil {
			return nil, err
		}
		out[setID] = append(out[setID], value)
	}
	return out, rows.Err()
}

func (r *TargetRepo) CountTargetsByType(ctx context.Context, targetSetID string) (map[model.TargetType]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT type, count(*) FROM target WHERE target_set_id = $1 GROUP BY type`, targetSetID)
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
	_, err := r.db.ExecContext(ctx, `UPDATE target SET state = $1 WHERE target_set_id = $2`, state, targetSetID)
	return err
}
