package storage

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xyuxu/xlens/internal/core/fingerprint"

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
		var createdRaw, updatedRaw []byte
		if err := rows.Scan(&rule.ID, &rule.Name, &rule.Field, &rule.Pattern, &rule.Regex, &createdRaw, &updatedRaw); err != nil {
			return nil, err
		}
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
	_, err := r.db.ExecContext(ctx, `INSERT INTO fingerprint_rule (id, name, field, pattern, regex, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		rule.ID, rule.Name, rule.Field, rule.Pattern, rule.Regex, formatTime(rule.CreatedAt), formatTime(rule.UpdatedAt))
	return err
}

func (r *FingerprintRepo) UpdateFingerprintRule(ctx context.Context, rule *fingerprint.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `UPDATE fingerprint_rule SET name = $1, field = $2, pattern = $3, regex = $4, updated_at = $5 WHERE id = $6`,
		rule.Name, rule.Field, rule.Pattern, rule.Regex, formatTime(rule.UpdatedAt), rule.ID)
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
		ph[i] = "$" + itoa(i+1)
		args[i] = id
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM fingerprint_rule WHERE id IN (`+strings.Join(ph, ",")+`)`, args...) //nolint:gosec // placeholders only
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// BulkCreateFingerprintRules seeds the library in a single transaction. The
// embedded catalog is ~18k rules; per-row autocommit would take minutes on
// PostgreSQL. Rows that duplicate an existing name+pattern (or each other) are
// skipped so upgrades stay idempotent.
func (r *FingerprintRepo) BulkCreateFingerprintRules(ctx context.Context, rules []fingerprint.Rule) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT name, pattern FROM fingerprint_rule`)
	if err != nil {
		return 0, err
	}
	seen := map[string]struct{}{}
	for rows.Next() {
		var name, pattern string
		if err := rows.Scan(&name, &pattern); err != nil {
			_ = rows.Close()
			return 0, err
		}
		seen[name+"|"+pattern] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()

	stmt, err := tx.PrepareContext(ctx, `INSERT INTO fingerprint_rule (id, name, field, pattern, regex, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`)
	if err != nil {
		return 0, err
	}
	defer func() { _ = stmt.Close() }()

	now := formatTime(time.Now().UTC())
	n := 0
	for i := range rules {
		rule := rules[i]
		if err := rule.Validate(); err != nil {
			continue
		}
		key := rule.Name + "|" + rule.Pattern
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if rule.ID == "" {
			rule.ID = "fp_" + uuid.NewString()
		}
		if _, err := stmt.ExecContext(ctx, rule.ID, rule.Name, rule.Field, rule.Pattern, rule.Regex, now, now); err != nil {
			continue
		}
		n++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}
