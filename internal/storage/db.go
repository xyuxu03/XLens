package storage

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver (CGO-free static builds)
)

// Connect opens the embedded SQLite database (the single storage engine,
// ADR 0007). DSN is a file path (":memory:" for tests). WAL + busy_timeout
// let the in-process workers/scheduler share the pool; write transactions
// use BEGIN IMMEDIATE (see sqlx.go).
func Connect(ctx context.Context, path string) (*sql.DB, error) {
	if path == "" {
		return nil, fmt.Errorf("database path is empty")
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
	return db, nil
}

// buildDSN turns a file path into a modernc DSN with the required PRAGMAs.
func buildDSN(path string) string {
	if path == ":memory:" {
		return "file::memory:?mode=memory&cache=shared"
	}
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "synchronous(NORMAL)")
	if !strings.Contains(path, "?") {
		return "file:" + path + "?" + q.Encode()
	}
	return path
}
