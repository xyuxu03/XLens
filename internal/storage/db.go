package storage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver "pgx" (Connect and migrations)
)

// ConnectOptions bounds the shared database/sql pool. Zero values keep the
// production defaults.
type ConnectOptions struct {
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// Connect opens the single PostgreSQL database used by XLens. dsn is a
// libpq/pgx connection string (postgres://... or keyword=value...). The
// returned *sql.DB is a bounded pool; XLens is a single control-plane process
// but workers and the scheduler share the pool.
func Connect(ctx context.Context, dsn string) (*sql.DB, error) {
	return ConnectWithOptions(ctx, dsn, ConnectOptions{})
}

// ConnectWithOptions is Connect with an explicit pool configuration.
func ConnectWithOptions(ctx context.Context, dsn string, opts ConnectOptions) (*sql.DB, error) {
	if err := validatePostgresDSN(dsn); err != nil {
		return nil, err
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	maxOpen := opts.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = 16
	}
	maxIdle := opts.MaxIdleConns
	if maxIdle < 0 {
		maxIdle = 0
	} else if maxIdle == 0 {
		maxIdle = 8
	}
	lifetime := opts.ConnMaxLifetime
	if lifetime <= 0 {
		lifetime = 30 * time.Minute
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	db.SetConnMaxLifetime(lifetime)
	db.SetConnMaxIdleTime(5 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	if err := verifyPostgres(pingCtx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("postgres self-check: %w", err)
	}
	return db, nil
}

func validatePostgresDSN(dsn string) error {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return fmt.Errorf("database is not configured; set database.host/user/password/dbname (or database.dsn) in config.yaml")
	}
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		return nil
	}
	// Keyword/value form, e.g. "host=127.0.0.1 port=5432 dbname=xlens".
	for _, key := range []string{"host=", "dbname=", "user=", "service="} {
		if strings.Contains(trimmed, key) {
			return nil
		}
	}
	return fmt.Errorf("unsupported database DSN: expected a PostgreSQL connection string (postgres://... or host=...); SQLite file paths are no longer accepted")
}

// verifyPostgres proves the connection is writable (not a hot standby) and
// that the basic catalog is reachable, instead of treating a successful TCP
// handshake as readiness.
func verifyPostgres(ctx context.Context, db *sql.DB) error {
	var one int
	if err := db.QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil {
		return fmt.Errorf("select 1: %w", err)
	}
	if one != 1 {
		return fmt.Errorf("select 1 returned %d", one)
	}
	var recovery bool
	if err := db.QueryRowContext(ctx, `SELECT pg_is_in_recovery()`).Scan(&recovery); err != nil {
		return fmt.Errorf("pg_is_in_recovery: %w", err)
	}
	if recovery {
		return fmt.Errorf("database is a read-only replica (pg_is_in_recovery=true); point XLens at the primary")
	}
	return nil
}

// Backup writes a transactionally consistent pg_dump custom-format archive.
// The destination is new and private; an interrupted/failed dump is removed.
// pg_dump is invoked with an argument vector (never a shell) under a bounded
// context so an unresponsive server cannot hang the CLI forever.
func Backup(ctx context.Context, dsn, destination string) error {
	if err := validatePostgresDSN(dsn); err != nil {
		return err
	}
	if strings.TrimSpace(destination) == "" {
		return fmt.Errorf("backup destination is empty")
	}
	destination, err := filepath.Abs(destination)
	if err != nil {
		return fmt.Errorf("resolve backup destination: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	// Claim the path atomically so we never overwrite an operator's backup.
	f, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create backup: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(destination)
		return err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.Remove(destination)
		}
	}()

	tool, err := pgToolCommandFor(dsn)
	if err != nil {
		return err
	}
	dumpCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(dumpCtx, "pg_dump", // #nosec G204 -- fixed binary; sanitized DSN/path are argument-array values
		"--format=custom",
		"--no-owner",
		"--no-privileges",
		"--file="+destination,
		tool.DSN,
	)
	cmd.Env = append(tool.Env, "PGCONNECT_TIMEOUT=10")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("pg_dump failed: %w: %s", err, sanitizeCommandOutput(stderr.String(), dsn, tool.Secret))
	}

	// Validate the archive before reporting success. pg_restore --list parses
	// the custom-format table of contents without touching a database.
	if err := verifyDump(ctx, destination); err != nil {
		return fmt.Errorf("verify backup: %w", err)
	}
	if err := os.Chmod(destination, 0o600); err != nil {
		return fmt.Errorf("chmod backup: %w", err)
	}
	complete = true
	return nil
}

func verifyDump(ctx context.Context, path string) error {
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(checkCtx, "pg_restore", "--list", path) // #nosec G204 -- fixed binary; path is an argument
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("pg_restore --list: %w: %s", err, sanitizeCommandOutput(stderr.String()))
	}
	return nil
}

// RestoreOffline restores a pg_dump archive into the configured PostgreSQL
// database. The caller must hold the data-directory instance lock and stop
// XLens; this function cannot make a running process safe. A pre-restore dump
// is the caller's rollback artifact (see `xlens restore`).
func RestoreOffline(ctx context.Context, dsn, source string) (string, error) {
	if err := validatePostgresDSN(dsn); err != nil {
		return "", err
	}
	if strings.TrimSpace(source) == "" {
		return "", fmt.Errorf("restore source is empty")
	}
	sourceAbs, err := filepath.Abs(source)
	if err != nil {
		return "", fmt.Errorf("resolve restore source: %w", err)
	}
	st, err := os.Stat(sourceAbs)
	if err != nil {
		return "", fmt.Errorf("restore source: %w", err)
	}
	if st.IsDir() {
		return "", fmt.Errorf("restore source must be a pg_dump archive file")
	}
	if err := verifyDump(ctx, sourceAbs); err != nil {
		return "", fmt.Errorf("source archive: %w", err)
	}

	tool, err := pgToolCommandFor(dsn)
	if err != nil {
		return "", err
	}
	restoreCtx, cancel := context.WithTimeout(ctx, 60*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(restoreCtx, "pg_restore", // #nosec G204 -- fixed binary; sanitized DSN/path are argument-array values
		"--clean",
		"--if-exists",
		"--no-owner",
		"--no-privileges",
		"--single-transaction",
		"--dbname="+tool.DSN,
		sourceAbs,
	)
	cmd.Env = append(tool.Env, "PGCONNECT_TIMEOUT=10")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("pg_restore failed: %w: %s", err, sanitizeCommandOutput(stderr.String(), dsn, tool.Secret))
	}
	return "", nil
}

// sanitizeCommandOutput keeps external-tool errors useful without dumping an
// unbounded log, a DSN, or a plaintext password into the CLI. Both the raw and
// percent-encoded password forms are redacted because tool stderr may echo
// either representation.
func sanitizeCommandOutput(s string, secrets ...string) string {
	s = strings.TrimSpace(s)
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		replacements := []string{secret, "[redacted]"}
		if escaped := url.QueryEscape(secret); escaped != secret {
			replacements = append(replacements, escaped, "[redacted]")
		}
		if escaped := url.PathEscape(secret); escaped != secret {
			replacements = append(replacements, escaped, "[redacted]")
		}
		s = strings.NewReplacer(replacements...).Replace(s)
	}
	if s == "" {
		return "(no stderr)"
	}
	const max = 4096
	if len(s) > max {
		s = s[:max] + "...(truncated)"
	}
	return s
}

// SQLSTATE helpers. pgx exposes *pgconn.PgError; mapping the two codes XLens
// cares about keeps service-layer sentinel errors stable across drivers.
func postgresError(err error) *pgconn.PgError {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr
	}
	return nil
}

func isUniqueViolation(err error) bool {
	pgErr := postgresError(err)
	return pgErr != nil && pgErr.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	pgErr := postgresError(err)
	return pgErr != nil && pgErr.Code == "23503"
}
