package storage

import (
	"context"
	"database/sql"
	"strings"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/cdn"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// CDNRepo persists the custom CDN rule library. String slices are stored as
// JSON arrays to keep rule reads and writes atomic at row level.
type CDNRepo struct {
	db *sql.DB
}

func NewCDNRepo(db *sql.DB) *CDNRepo { return &CDNRepo{db: db} }

const cdnRuleColumns = `id, provider, cidrs, cname_suffixes, enabled, created_at, updated_at`

type cdnRuleScanner interface {
	Scan(dest ...any) error
}

func scanCDNRule(scanner cdnRuleScanner) (*cdn.Rule, error) {
	var rule cdn.Rule
	var cidrsRaw, suffixesRaw, createdRaw, updatedRaw []byte
	var enabled int
	if err := scanner.Scan(&rule.ID, &rule.Provider, &cidrsRaw, &suffixesRaw, &enabled, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	rule.CIDRs = stringSlice(cidrsRaw)
	rule.CNAMESuffixes = stringSlice(suffixesRaw)
	rule.Enabled = enabled != 0
	rule.CreatedAt = parseTime(createdRaw)
	rule.UpdatedAt = parseTime(updatedRaw)
	return &rule, nil
}

func (r *CDNRepo) ListCDNRules(ctx context.Context) ([]cdn.Rule, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+cdnRuleColumns+` FROM cdn_rule ORDER BY updated_at DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]cdn.Rule, 0)
	for rows.Next() {
		rule, err := scanCDNRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rule)
	}
	return out, rows.Err()
}

func (r *CDNRepo) GetCDNRule(ctx context.Context, id string) (*cdn.Rule, error) {
	rule, err := scanCDNRule(r.db.QueryRowContext(ctx, `SELECT `+cdnRuleColumns+` FROM cdn_rule WHERE id = ?`, id))
	if isNoRows(err) {
		return nil, model.ErrNotFound
	}
	return rule, err
}

func (r *CDNRepo) CreateCDNRule(ctx context.Context, rule *cdn.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	if rule.ID == "" {
		rule.ID = "cdn_" + uuid.NewString()
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO cdn_rule (`+cdnRuleColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		rule.ID, rule.Provider, mustJSON(rule.CIDRs), mustJSON(rule.CNAMESuffixes), cdnBoolInt(rule.Enabled), formatTime(rule.CreatedAt), formatTime(rule.UpdatedAt))
	return err
}

func (r *CDNRepo) UpdateCDNRule(ctx context.Context, rule *cdn.Rule) error {
	if err := rule.Validate(); err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `UPDATE cdn_rule SET provider = ?, cidrs = ?, cname_suffixes = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		rule.Provider, mustJSON(rule.CIDRs), mustJSON(rule.CNAMESuffixes), cdnBoolInt(rule.Enabled), formatTime(rule.UpdatedAt), rule.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

func (r *CDNRepo) DeleteCDNRules(ctx context.Context, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM cdn_rule WHERE id IN (`+strings.Join(placeholders, ",")+`)`, args...) //nolint:gosec // placeholders only
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func cdnBoolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
