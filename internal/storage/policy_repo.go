package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// PolicyRepo persists project-owned scan policies in the scan_policy table.
type PolicyRepo struct {
	db *sql.DB
}

func NewPolicyRepo(db *sql.DB) *PolicyRepo { return &PolicyRepo{db: db} }

const policySelect = `SELECT id, project_id, name, preset, spec, created_at FROM scan_policy`

func scanPolicyDefinition(row *sql.Rows) (*model.PolicyDefinition, error) {
	var p model.PolicyDefinition
	var spec, createdRaw []byte
	if err := row.Scan(&p.ID, &p.ProjectID, &p.Name, &p.Preset, &spec, &createdRaw); err != nil {
		return nil, err
	}
	p.Spec = append([]byte(nil), spec...)
	p.CreatedAt = parseTime(createdRaw)
	return &p, nil
}

func (r *PolicyRepo) CreatePolicy(ctx context.Context, p *model.PolicyDefinition) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO scan_policy (id, project_id, name, preset, spec, created_at)
VALUES (?, ?, ?, ?, ?, ?)`,
		p.ID, p.ProjectID, p.Name, p.Preset, string(p.Spec), formatTime(p.CreatedAt))
	return mapPolicyWriteError(err)
}

func (r *PolicyRepo) GetPolicy(ctx context.Context, id string) (*model.PolicyDefinition, error) {
	rows, err := r.db.QueryContext(ctx, policySelect+` WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanPolicyDefinition, model.ErrNotFound)
}

func (r *PolicyRepo) GetPolicyByName(ctx context.Context, projectID, name string) (*model.PolicyDefinition, error) {
	rows, err := r.db.QueryContext(ctx, policySelect+` WHERE project_id = ? AND name = ?`, projectID, name)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanPolicyDefinition, model.ErrNotFound)
}

func (r *PolicyRepo) ListPolicies(ctx context.Context, projectID string) ([]*model.PolicyDefinition, error) {
	rows, err := r.db.QueryContext(ctx, policySelect+` WHERE project_id = ? ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanPolicyDefinition)
}

func (r *PolicyRepo) UpdatePolicy(ctx context.Context, p *model.PolicyDefinition) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE scan_policy SET name = ?, preset = ?, spec = ? WHERE id = ?`,
		p.Name, p.Preset, string(p.Spec), p.ID)
	if err != nil {
		return mapPolicyWriteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *PolicyRepo) DeletePolicy(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM scan_policy WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return model.ErrNotFound
	}
	return nil
}

// mapPolicyWriteError gives both storage backends the same stable conflict
// and missing-project errors instead of leaking driver-specific failures.
func mapPolicyWriteError(err error) error {
	if err == nil {
		return nil
	}
	var sqliteErr interface{ Code() int }
	if errors.As(err, &sqliteErr) {
		switch sqliteErr.Code() {
		case 1555, 2067: // SQLITE_CONSTRAINT_PRIMARYKEY / UNIQUE
			return model.ErrConflict
		case 787: // SQLITE_CONSTRAINT_FOREIGNKEY
			return model.ErrNotFound
		}
	}
	return err
}
