package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var (
	ErrSensitiveRuleNotFound         = errors.New("sensitive rule not found")
	ErrSensitiveRuleExists           = errors.New("sensitive rule already exists")
	ErrSensitiveRuleOverrideNotFound = errors.New("sensitive rule override not found")
)

// SensitiveRule is one user-defined sensitive-content rule. ProjectID nil
// means a global custom rule; non-nil means project-local.
type SensitiveRule struct {
	ID          string
	ProjectID   *string
	Name        string
	Pattern     string
	Keywords    []string
	Severity    string
	ValueGroup  int
	Enabled     bool
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SensitiveRuleOverride is a project-level enable/disable override for a
// builtin or global custom rule. RuleID is "builtin:<id>" or a custom UUID.
type SensitiveRuleOverride struct {
	ProjectID string
	RuleID    string
	Enabled   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SensitiveRuleQuery filters custom rules. ProjectID nil lists global rules;
// non-nil lists global + that project's rules.
type SensitiveRuleQuery struct {
	ProjectID *string
	Enabled   *bool
	Limit     int
	Offset    int
}

type SensitiveRuleRepo struct {
	db *sql.DB
}

func NewSensitiveRuleRepo(db *sql.DB) *SensitiveRuleRepo { return &SensitiveRuleRepo{db: db} }

const sensitiveRuleSelect = `SELECT id, project_id, name, pattern, keywords, severity,
    value_group, enabled, description, created_at, updated_at FROM sensitive_rule`

func scanSensitiveRule(row *sql.Rows) (*SensitiveRule, error) {
	var r SensitiveRule
	var projectID sql.NullString
	var keywordsRaw, createdRaw, updatedRaw []byte
	if err := row.Scan(&r.ID, &projectID, &r.Name, &r.Pattern, &keywordsRaw, &r.Severity,
		&r.ValueGroup, &r.Enabled, &r.Description, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	if projectID.Valid {
		pid := projectID.String
		r.ProjectID = &pid
	}
	r.Keywords = stringSlice(keywordsRaw)
	r.CreatedAt = parseTime(createdRaw)
	r.UpdatedAt = parseTime(updatedRaw)
	return &r, nil
}

func (r *SensitiveRuleRepo) CreateSensitiveRule(ctx context.Context, rule *SensitiveRule) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO sensitive_rule (id, project_id, name, pattern, keywords, severity, value_group, enabled, description, created_at, updated_at)
VALUES ($1, NULLIF($2, ''), $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		rule.ID, projectIDValue(rule.ProjectID), rule.Name, rule.Pattern, mustJSON(rule.Keywords),
		rule.Severity, rule.ValueGroup, rule.Enabled, rule.Description, formatTime(rule.CreatedAt), formatTime(rule.UpdatedAt))
	if isUniqueViolation(err) {
		return ErrSensitiveRuleExists
	}
	return err
}

func (r *SensitiveRuleRepo) GetSensitiveRule(ctx context.Context, id string) (*SensitiveRule, error) {
	rows, err := r.db.QueryContext(ctx, sensitiveRuleSelect+` WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanSensitiveRule, ErrSensitiveRuleNotFound)
}

// GetSensitiveRuleForProject returns a global rule or one owned by projectID.
// A rule belonging to another project is reported as not found.
func (r *SensitiveRuleRepo) GetSensitiveRuleForProject(ctx context.Context, projectID, id string) (*SensitiveRule, error) {
	rows, err := r.db.QueryContext(ctx, sensitiveRuleSelect+`
WHERE id = $1 AND (project_id IS NULL OR project_id = $2)`, id, projectID)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanSensitiveRule, ErrSensitiveRuleNotFound)
}

func (r *SensitiveRuleRepo) ListSensitiveRules(ctx context.Context, q SensitiveRuleQuery) ([]*SensitiveRule, error) {
	where, args := sensitiveRuleWhere(q)
	if q.Limit <= 0 {
		q.Limit = 100
	}
	if q.Limit > 1000 {
		q.Limit = 1000
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	args = append(args, q.Limit, q.Offset)
	rows, err := r.db.QueryContext(ctx, sensitiveRuleSelect+where+`
ORDER BY updated_at DESC, id ASC LIMIT $1 OFFSET $2`, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanSensitiveRule)
}

// ListAllSensitiveRulesForProject returns every global and project-owned rule.
// Engine snapshots must not silently truncate at the console page size.
func (r *SensitiveRuleRepo) ListAllSensitiveRulesForProject(ctx context.Context, projectID string) ([]*SensitiveRule, error) {
	rows, err := r.db.QueryContext(ctx, sensitiveRuleSelect+`
WHERE project_id IS NULL OR project_id = $1
ORDER BY updated_at DESC, id ASC`, projectID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanSensitiveRule)
}

func (r *SensitiveRuleRepo) CountSensitiveRules(ctx context.Context, q SensitiveRuleQuery) (int, error) {
	where, args := sensitiveRuleWhere(q)
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sensitive_rule`+where, args...).Scan(&n)
	return n, err
}

func sensitiveRuleWhere(q SensitiveRuleQuery) (string, []any) {
	var clauses []string
	var args []any
	if q.ProjectID == nil {
		clauses = append(clauses, `project_id IS NULL`)
	} else {
		args = append(args, *q.ProjectID)
		clauses = append(clauses, `(project_id IS NULL OR project_id = $`+itoa(len(args))+`)`)
	}
	if q.Enabled != nil {
		args = append(args, *q.Enabled)
		clauses = append(clauses, `enabled = $`+itoa(len(args)))
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + joinAnd(clauses), args
}

func joinAnd(parts []string) string {
	out := parts[0]
	for _, p := range parts[1:] {
		out += " AND " + p
	}
	return out
}

func (r *SensitiveRuleRepo) UpdateSensitiveRule(ctx context.Context, rule *SensitiveRule) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE sensitive_rule SET name = $1, pattern = $2, keywords = $3, severity = $4, value_group = $5, enabled = $6,
    description = $7, updated_at = $8 WHERE id = $9`,
		rule.Name, rule.Pattern, mustJSON(rule.Keywords), rule.Severity, rule.ValueGroup, rule.Enabled,
		rule.Description, formatTime(rule.UpdatedAt), rule.ID)
	if isUniqueViolation(err) {
		return ErrSensitiveRuleExists
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSensitiveRuleNotFound
	}
	return nil
}

func (r *SensitiveRuleRepo) SetSensitiveRuleEnabled(ctx context.Context, id string, enabled bool, updatedAt time.Time) error {
	res, err := r.db.ExecContext(ctx, `UPDATE sensitive_rule SET enabled = $1, updated_at = $2 WHERE id = $3`,
		enabled, formatTime(updatedAt), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSensitiveRuleNotFound
	}
	return nil
}

func (r *SensitiveRuleRepo) DeleteSensitiveRule(ctx context.Context, id string) error {
	return withTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sensitive_rule_override WHERE rule_id = $1`, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM sensitive_rule WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrSensitiveRuleNotFound
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Project-level overrides
// ---------------------------------------------------------------------------

const sensitiveOverrideSelect = `SELECT project_id, rule_id, enabled, created_at, updated_at
FROM sensitive_rule_override`

func scanSensitiveOverride(row *sql.Rows) (*SensitiveRuleOverride, error) {
	var o SensitiveRuleOverride
	var createdRaw, updatedRaw []byte
	if err := row.Scan(&o.ProjectID, &o.RuleID, &o.Enabled, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	o.CreatedAt = parseTime(createdRaw)
	o.UpdatedAt = parseTime(updatedRaw)
	return &o, nil
}

func (r *SensitiveRuleRepo) GetSensitiveRuleOverride(ctx context.Context, projectID, ruleID string) (*SensitiveRuleOverride, error) {
	rows, err := r.db.QueryContext(ctx, sensitiveOverrideSelect+` WHERE project_id = $1 AND rule_id = $2`, projectID, ruleID)
	if err != nil {
		return nil, err
	}
	return collectOne(rows, scanSensitiveOverride, ErrSensitiveRuleOverrideNotFound)
}

func (r *SensitiveRuleRepo) ListSensitiveRuleOverrides(ctx context.Context, projectID string) ([]*SensitiveRuleOverride, error) {
	rows, err := r.db.QueryContext(ctx, sensitiveOverrideSelect+` WHERE project_id = $1 ORDER BY rule_id`, projectID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanSensitiveOverride)
}

func (r *SensitiveRuleRepo) SetSensitiveRuleOverride(ctx context.Context, o *SensitiveRuleOverride) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO sensitive_rule_override (project_id, rule_id, enabled, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (project_id, rule_id) DO UPDATE SET
    enabled = excluded.enabled,
    updated_at = excluded.updated_at`,
		o.ProjectID, o.RuleID, o.Enabled, formatTime(o.CreatedAt), formatTime(o.UpdatedAt))
	return err
}

func (r *SensitiveRuleRepo) DeleteSensitiveRuleOverride(ctx context.Context, projectID, ruleID string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM sensitive_rule_override WHERE project_id = $1 AND rule_id = $2`, projectID, ruleID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSensitiveRuleOverrideNotFound
	}
	return nil
}

func projectIDValue(projectID *string) string {
	if projectID == nil {
		return ""
	}
	return *projectID
}
