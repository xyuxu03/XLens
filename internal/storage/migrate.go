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
	_ "modernc.org/sqlite" // driver registration for database/sql
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migrate applies the embedded SQLite schema.
func Migrate(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		return fmt.Errorf("open sqlite: %w", err)
	}
	defer func() { _ = db.Close() }()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("migrations fs: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, sub)
	if err != nil {
		return fmt.Errorf("goose provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// SQLite dialect helpers
// ---------------------------------------------------------------------------

const timeLayout = time.RFC3339Nano

// formatTime renders a timestamp for storage.
func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

// parseTime reads a stored timestamp. Zero values come back as NULL.
func parseTime(raw []byte) time.Time {
	if len(raw) == 0 {
		return time.Time{}
	}
	t, err := time.Parse(timeLayout, string(raw))
	if err != nil {
		return time.Time{}
	}
	return t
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
		return &t
	}
	return nil
}

// isNoRows maps the sql sentinel to the model error.
func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// immediateTx runs fn inside a BEGIN IMMEDIATE transaction on a dedicated
// connection. SQLite has no row locks; taking the write lock up front is the
// equivalent of the PG SKIP LOCKED lease pattern and prevents mid-transaction
// SQLITE_BUSY surprises that deferred BEGIN can hit. Statements run directly
// on the connection; any open Rows must be closed before fn returns.
func immediateTx(ctx context.Context, db *sql.DB, fn func(conn *sql.Conn) error) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK") //nolint:contextcheck // rollback must run even when ctx is cancelled
		}
	}()
	if err := fn(conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}
