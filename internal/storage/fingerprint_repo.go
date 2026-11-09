package storage

import (
	"context"
	"database/sql"
	"strings"

	"github.com/xyuxu/xlens/internal/core/fingerprint"
	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// FingerprintRepo persists the custom fingerprint rule library.
type FingerprintRepo struct {
	db *sql.DB
}

func NewFingerprintRepo(db *sql.DB) *FingerprintRepo { return &FingerprintRepo{db: db} }

func (r *FingerprintRepo) ListFingerprintRules(ctx context.Context) ([]fingerprint.Rule, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name, field, pattern, regex, created_at, updated_at FROM fingerprint_rule ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []fingerprint.Rule
	for rows.Next() {
		var rule fingerprint.Rule
		var regex int
		var createdRaw, updatedRaw []byte
		if err := rows.Scan(&rule.ID, &rule.Name, &rule.Field, &rule.Pattern, &regex, &createdRaw, &updatedRaw); err != nil {
			return nil, err
		}
		rule.Regex = regex != 0
		rule.CreatedAt = parseTime(createdRaw)
		rule.UpdatedAt = parseTime(updatedRaw)
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *FingerprintRepo) CreateFingerprintRule(ctx context.Context, rule *fingerprint.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	if rule.ID == "" {
		rule.ID = "fp_" + uuid.NewString()
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO fingerprint_rule (id, name, field, pattern, regex, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		rule.ID, rule.Name, rule.Field, rule.Pattern, boolInt(rule.Regex), formatTime(rule.CreatedAt), formatTime(rule.UpdatedAt))
	return err
}

func (r *FingerprintRepo) UpdateFingerprintRule(ctx context.Context, rule *fingerprint.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `UPDATE fingerprint_rule SET name = ?, field = ?, pattern = ?, regex = ?, updated_at = ? WHERE id = ?`,
		rule.Name, rule.Field, rule.Pattern, boolInt(rule.Regex), formatTime(rule.UpdatedAt), rule.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *FingerprintRepo) DeleteFingerprintRules(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM fingerprint_rule WHERE id IN (`+strings.Join(ph, ",")+`)`, args...) //nolint:gosec // placeholders only
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
