package storage

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/pressly/goose/v3"
)

// PostgreSQL schema. This is the single production schema: the historical
// SQLite migration set and its one-shot importer were removed.
//
//go:embed migrations_pg/*.sql
var migrationsFS embed.FS

// Migrate applies the embedded PostgreSQL schema. dsn is a PostgreSQL
// connection string; an SQLite file path is rejected by Connect.
func Migrate(ctx context.Context, dsn string) error {
	if err := validatePostgresDSN(dsn); err != nil {
		return err
	}
	// Migrations run on the plain pgx database/sql driver. The embedded schema
	// is native PostgreSQL: "$n" placeholders, JSONB, TIMESTAMPTZ and BOOLEAN.
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open postgres: %w", err)
	}
	defer func() { _ = db.Close() }()
	sub, err := fs.Sub(migrationsFS, "migrations_pg")
	if err != nil {
		return fmt.Errorf("migrations fs: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, sub)
	if err != nil {
		return fmt.Errorf("goose provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("migrate up: %w", err)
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
