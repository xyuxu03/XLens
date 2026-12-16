package storage

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"time"
)

// SchemaVersion is the version reported by the system API for the current
// initialized schema. The schema is initialized, not migrated; this constant
// changes only when the initial schema contract changes.
const SchemaVersion int64 = 1

// PostgreSQL schema — single idempotent initialization SQL. The schema has no
// versioned migration set: every boot runs the same CREATE ... IF NOT EXISTS
// definition on an already-initialized database.
//
//go:embed schema.sql
var schemaSQL string

// InitSchema ensures the embedded PostgreSQL schema exists. dsn is a
// PostgreSQL connection string; an SQLite file path is rejected by Connect.
// The whole initialization runs in one transaction under an advisory lock, so
// concurrent boots are safe and a partial failure leaves no schema behind.
func InitSchema(ctx context.Context, dsn string) error {
	if err := validatePostgresDSN(dsn); err != nil {
		return err
	}
	// Initialization runs on the plain pgx database/sql driver. The embedded
	// schema is native PostgreSQL: JSONB, TIMESTAMPTZ and BOOLEAN.
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open postgres: %w", err)
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin schema init: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(742000001)`); err != nil {
		return fmt.Errorf("lock schema init: %w", err)
	}
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("init schema: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema init: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Shared value helpers
// ---------------------------------------------------------------------------

const timeLayout = time.RFC3339Nano

// formatTime renders a timestamp for a TIMESTAMPTZ parameter. pgx encodes the
// string in text format, which PostgreSQL parses as an absolute instant; the
// value is normalized to UTC so callers never depend on the process-local
// timezone.
func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

// parseTime reads a TIMESTAMPTZ column scanned into bytes. database/sql
// converts the driver's time.Time to RFC3339Nano; normalizing to UTC keeps the
// API JSON representation stable (trailing "Z") regardless of the server's
// local timezone.
func parseTime(raw []byte) time.Time {
	if len(raw) == 0 {
		return time.Time{}
	}
	t, err := time.Parse(timeLayout, string(raw))
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// nullableTime converts an optional timestamp to a storable value.
func nullableTime(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return formatTime(*t)
}

// scanTimePtr scans a nullable timestamp column.
func scanTimePtr(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	if t, err := time.Parse(timeLayout, ns.String); err == nil && !t.IsZero() {
		t = t.UTC()
		return &t
	}
	return nil
}

// isNoRows maps the sql sentinel to the model error.
func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// withTx runs fn in a PostgreSQL transaction. Unlike SQLite's BEGIN IMMEDIATE
// there is no database-wide write lock; correctness comes from row locks
// (SELECT ... FOR UPDATE SKIP LOCKED), unique indexes and sequences. Callers
// that need serialization express it explicitly.
func withTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
