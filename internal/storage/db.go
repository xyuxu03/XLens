package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver (CGO-free static builds)
)

// Connect opens the embedded SQLite database (the single storage engine,
// ADR 0007). DSN is a file path (":memory:" for tests). WAL + busy_timeout
// let the in-process workers/scheduler share the pool; write transactions
// use BEGIN IMMEDIATE (see migrate.go).
func Connect(ctx context.Context, path string) (*sql.DB, error) {
	if path == "" {
		return nil, fmt.Errorf("database path is empty")
	}
	if err := ensureDatabaseFile(path); err != nil {
		return nil, fmt.Errorf("prepare sqlite file: %w", err)
	}
	dsn := buildDSN(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Workers, scheduler and REST share one process; a bounded pool with a
	// generous busy timeout serializes writers cleanly.
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	db.SetConnMaxLifetime(0)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if err := verifySQLitePragmas(pingCtx, db, path); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite pragma self-check: %w", err)
	}
	return db, nil
}

// ensureDatabaseFile gives program-created databases private permissions from
// the outset. Existing files are deliberately never chmodded by XLens.
func ensureDatabaseFile(path string) error {
	filename, ok := DatabaseFilePath(path)
	if !ok {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// DatabaseFilePath resolves the local file represented by a plain path or
// file: DSN. It returns false for memory, read-only and non-local databases.
func DatabaseFilePath(path string) (string, bool) {
	base, rawQuery, _ := strings.Cut(path, "?")
	query, _ := url.ParseQuery(rawQuery)
	if mode := query.Get("mode"); mode == "memory" || mode == "ro" {
		return "", false
	}
	if strings.HasPrefix(base, "file:") {
		u, err := url.Parse(base)
		if err != nil || (u.Host != "" && u.Host != "localhost") {
			return "", false
		}
		if u.Path != "" {
			base = u.Path
		} else {
			base = u.Opaque
		}
		if decoded, err := url.PathUnescape(base); err == nil {
			base = decoded
		}
	}
	if base == "" || base == ":memory:" {
		return "", false
	}
	return base, true
}

// buildDSN turns a file path into a modernc DSN with the required PRAGMAs.
// Existing DSN options are preserved, while safety-critical _pragma values are
// replaced rather than silently discarded or allowed to contradict this list.
func buildDSN(path string) string {
	if path == ":memory:" {
		return "file::memory:?mode=memory&cache=shared" + requiredPragmaQuery()
	}
	base := path
	rawQuery := ""
	if before, after, ok := strings.Cut(path, "?"); ok {
		base, rawQuery = before, after
	}
	if !strings.HasPrefix(base, "file:") {
		base = "file:" + base
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		q = url.Values{}
	}
	q.Del("_pragma")
	for _, pragma := range requiredPragmas {
		q.Add("_pragma", pragma)
	}
	return base + "?" + q.Encode()
}

var requiredPragmas = []string{
	"journal_mode(WAL)",
	"busy_timeout(10000)",
	"foreign_keys(1)",
	"synchronous(NORMAL)",
}

func requiredPragmaQuery() string {
	q := url.Values{}
	for _, pragma := range requiredPragmas {
		q.Add("_pragma", pragma)
	}
	return "&" + q.Encode()
}

func verifySQLitePragmas(ctx context.Context, db *sql.DB, path string) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	checks := []struct {
		name string
		want int
	}{
		{name: "foreign_keys", want: 1},
		{name: "busy_timeout", want: 10000},
		{name: "synchronous", want: 1},
	}
	for _, check := range checks {
		var got int
		if err := conn.QueryRowContext(ctx, "PRAGMA "+check.name).Scan(&got); err != nil {
			return fmt.Errorf("%s: %w", check.name, err)
		}
		if got != check.want {
			return fmt.Errorf("%s=%d, want %d", check.name, got, check.want)
		}
	}
	// In-memory SQLite cannot use WAL; all file-backed databases must do so.
	if path != ":memory:" && !strings.Contains(path, "mode=memory") {
		var journalMode string
		if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
			return fmt.Errorf("journal_mode: %w", err)
		}
		if !strings.EqualFold(journalMode, "wal") {
			return fmt.Errorf("journal_mode=%s, want wal", journalMode)
		}
	}
	return nil
}

// QuickCheck verifies SQLite's structural integrity and returns every failed
// check row instead of treating a successfully executed query as proof.
func QuickCheck(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA quick_check")
	if err != nil {
		return fmt.Errorf("quick_check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var failures []string
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return fmt.Errorf("quick_check scan: %w", err)
		}
		if !strings.EqualFold(result, "ok") {
			failures = append(failures, result)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("quick_check rows: %w", err)
	}
	if len(failures) > 0 {
		return fmt.Errorf("quick_check failed: %s", strings.Join(failures, "; "))
	}
	return nil
}

// Backup writes a transactionally consistent online snapshot with VACUUM INTO.
// The destination is new, private, and independently quick_checked before it is
// reported as successful. An interrupted/failed backup is removed.
func Backup(ctx context.Context, db *sql.DB, destination string) error {
	if db == nil {
		return fmt.Errorf("source database is not configured")
	}
	if strings.TrimSpace(destination) == "" {
		return fmt.Errorf("backup destination is empty")
	}
	if err := QuickCheck(ctx, db); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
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
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "VACUUM INTO ?", destination); err != nil {
		return fmt.Errorf("vacuum into: %w", err)
	}
	// VACUUM INTO may apply its own mode after creating the output. This file
	// was created by us above, so tightening its mode is safe and intentional.
	if err := os.Chmod(destination, 0o600); err != nil {
		return err
	}
	if err := checkSQLiteFile(ctx, destination); err != nil {
		return fmt.Errorf("verify backup: %w", err)
	}
	complete = true
	return nil
}

func checkSQLiteFile(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := db.PingContext(ctx); err != nil {
		return err
	}
	return QuickCheck(ctx, db)
}

// RestoreOffline validates source, copies it to a same-filesystem staging file,
// quick_checks that file, then atomically replaces path. The caller must hold
// the data-directory instance lock so no live control plane can use the DB.
// The previous DB is retained and its path returned for manual rollback.
func RestoreOffline(ctx context.Context, path, source string) (rollback string, retErr error) {
	if path == "" || source == "" {
		return "", fmt.Errorf("database and backup paths are required")
	}
	pathAbs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	sourceAbs, err := filepath.Abs(source)
	if err != nil {
		return "", err
	}
	if pathAbs == sourceAbs {
		return "", fmt.Errorf("restore source must differ from the live database")
	}
	if err := checkSQLiteFile(ctx, sourceAbs); err != nil {
		return "", fmt.Errorf("source backup: %w", err)
	}
	dir := filepath.Dir(pathAbs)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	staged, err := os.CreateTemp(dir, ".xlens-restore-*.db")
	if err != nil {
		return "", err
	}
	stagedPath := staged.Name()
	if err := staged.Close(); err != nil {
		_ = os.Remove(stagedPath)
		return "", err
	}
	defer func() {
		if retErr != nil {
			_ = os.Remove(stagedPath)
		}
	}()
	if err := copyPrivateFile(sourceAbs, stagedPath); err != nil {
		return "", err
	}
	if err := checkSQLiteFile(ctx, stagedPath); err != nil {
		return "", fmt.Errorf("staged restore: %w", err)
	}
	_ = os.Remove(stagedPath + "-wal")
	_ = os.Remove(stagedPath + "-shm")

	if _, err := os.Stat(pathAbs); err == nil {
		// Flush any committed WAL left by a previous crash before copying the
		// rollback image or retiring sidecars. The instance lock makes this safe.
		if err := checkpointSQLiteFile(ctx, pathAbs); err != nil {
			return "", fmt.Errorf("checkpoint current database: %w", err)
		}
		old, err := os.CreateTemp(dir, ".xlens-pre-restore-*.db")
		if err != nil {
			return "", err
		}
		rollback = old.Name()
		if err := old.Close(); err != nil {
			_ = os.Remove(rollback)
			return "", err
		}
		if err := copyPrivateFile(pathAbs, rollback); err != nil {
			_ = os.Remove(rollback)
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	// Old sidecars belong to the replaced inode and must never be replayed on
	// the restored snapshot.
	for _, sidecar := range []string{pathAbs + "-wal", pathAbs + "-shm"} {
		if err := os.Remove(sidecar); err != nil && !errors.Is(err, os.ErrNotExist) {
			return rollback, err
		}
	}
	if err := os.Rename(stagedPath, pathAbs); err != nil {
		return rollback, err
	}
	if err := checkSQLiteFile(ctx, pathAbs); err != nil {
		_ = os.Remove(pathAbs)
		_ = os.Remove(pathAbs + "-wal")
		_ = os.Remove(pathAbs + "-shm")
		if rollback != "" {
			if restoreErr := os.Rename(rollback, pathAbs); restoreErr != nil {
				return rollback, errors.Join(err, restoreErr)
			}
		}
		return rollback, fmt.Errorf("restored database verification failed; rolled back: %w", err)
	}
	return rollback, nil
}

func checkpointSQLiteFile(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := db.PingContext(ctx); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return err
	}
	return db.Close()
}

func copyPrivateFile(source, destination string) (retErr error) {
	in, err := os.Open(source) // #nosec G304 -- operator-selected local backup path
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		_ = out.Close()
		if retErr != nil {
			_ = os.Remove(destination)
		}
	}()
	if err := out.Chmod(0o600); err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	return out.Close()
}
