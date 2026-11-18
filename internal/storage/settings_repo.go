package storage

import (
	"context"
	"database/sql"
)

// SettingsRepo persists runtime settings overrides: a thin KV layer whose
// values take precedence over the static config.yaml config. Deleting a key
// (or storing "") falls back to the yaml value.
type SettingsRepo struct {
	db *sql.DB
}

func NewSettingsRepo(db *sql.DB) *SettingsRepo { return &SettingsRepo{db: db} }

// GetSetting returns the override value for key and whether an override row
// exists (a row with an empty value is a stored empty override, distinct
// from "no override" — the service layer decides how to treat it).
func (r *SettingsRepo) GetSetting(ctx context.Context, key string) (value string, set bool, err error) {
	var v string
	err = r.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// SetSetting upserts the override value for key.
func (r *SettingsRepo) SetSetting(ctx context.Context, key, value string) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO settings (key, value, updated_at) VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value)
	return err
}

// DeleteSetting removes the override for key (yaml fallback resumes).
func (r *SettingsRepo) DeleteSetting(ctx context.Context, key string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	return err
}
