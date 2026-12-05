package storage

import (
	"context"
	"database/sql"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

type FalsePositiveRepo struct{ db *sql.DB }

func NewFalsePositiveRepo(db *sql.DB) *FalsePositiveRepo { return &FalsePositiveRepo{db: db} }

const falsePositiveSelect = `SELECT id, project_id, template_id, target, matcher, reason, enabled, created_by, created_at, updated_at FROM finding_suppression`

func scanFalsePositive(row *sql.Rows) (*model.FalsePositive, error) {
	var r model.FalsePositive
	var created, updated []byte
	if err := row.Scan(&r.ID, &r.ProjectID, &r.TemplateID, &r.Target, &r.Matcher, &r.Reason, &r.Enabled, &r.CreatedBy, &created, &updated); err != nil {
		return nil, err
	}
	r.CreatedAt = parseTime(created)
	r.UpdatedAt = parseTime(updated)
	return &r, nil
}

func (r *FalsePositiveRepo) CreateFalsePositive(ctx context.Context, rule *model.FalsePositive) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO finding_suppression
		(id, project_id, template_id, target, matcher, reason, enabled, created_by, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, rule.ID, rule.ProjectID, rule.TemplateID, rule.Target,
		rule.Matcher, rule.Reason, rule.Enabled, rule.CreatedBy, formatTime(rule.CreatedAt), formatTime(rule.UpdatedAt))
	return err
}

func (r *FalsePositiveRepo) UpdateFalsePositive(ctx context.Context, rule *model.FalsePositive) error {
	res, err := r.db.ExecContext(ctx, `UPDATE finding_suppression SET project_id = $1, template_id = $2, target = $3, matcher = $4, reason = $5, enabled = $6, updated_at = $7 WHERE id = $8`,
		rule.ProjectID, rule.TemplateID, rule.Target, rule.Matcher, rule.Reason, rule.Enabled, formatTime(rule.UpdatedAt), rule.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *FalsePositiveRepo) GetFalsePositive(ctx context.Context, id string) (*model.FalsePositive, error) {
	rows, err := r.db.QueryContext(ctx, falsePositiveSelect+` WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanFalsePositive, model.ErrNotFound)
}

func (r *FalsePositiveRepo) ListFalsePositives(ctx context.Context) ([]*model.FalsePositive, error) {
	rows, err := r.db.QueryContext(ctx, falsePositiveSelect+` ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanFalsePositive)
}

func (r *FalsePositiveRepo) DeleteFalsePositive(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM finding_suppression WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}
