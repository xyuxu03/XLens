// Package storagetest provides isolated PostgreSQL stores for tests.
//
// PostgreSQL integration tests are opt-in: create a .xlens-test-dsn file at
// the repository root (or run `make test-pg TEST_DSN=...`). Every Open call
// creates a private schema, initializes the real PostgreSQL schema there, and
// drops it on cleanup. Without the file the tests skip explicitly (they never silently
// pass).
package storagetest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
)

// DSN returns the configured test DSN, skipping the test when it is absent.
func DSN(t testing.TB) string {
	t.Helper()
	dsn := strings.TrimSpace(readTestDSN(t))
	if dsn == "" {
		t.Skip("PostgreSQL integration tests skipped: create .xlens-test-dsn or run make test-pg TEST_DSN=...")
	}
	return dsn
}

// readTestDSN reads the gitignored repository-root file. Tests stay
// environment-free: the file is the single opt-in mechanism.
func readTestDSN(t testing.TB) string {
	t.Helper()
	path := filepath.Join(repoRoot(t), ".xlens-test-dsn")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func repoRoot(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

// Open returns an initialized, isolated PostgreSQL store.
func Open(t testing.TB) *storage.Store {
	t.Helper()
	store, _ := OpenWithDB(t)
	return store
}

// OpenWithDB is Open plus the underlying pool for tests that issue SQL
// directly (dashboard aggregates, CAS transitions, ...).
func OpenWithDB(t testing.TB) (*storage.Store, *sql.DB) {
	t.Helper()
	store, db, _ := OpenWithDSN(t)
	return store, db
}

// OpenWithDSN is OpenWithDB plus the schema-qualified DSN, for tests that
// deliberately close and reopen the pool.
func OpenWithDSN(t testing.TB) (*storage.Store, *sql.DB, string) {
	t.Helper()
	base := DSN(t)
	ctx := context.Background()
	schema := "xlens_test_" + randomSuffix(t)
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open admin database: %v", err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+quoteIdent(schema)); err != nil {
		_ = admin.Close()
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+quoteIdent(schema)+" CASCADE")
		_ = admin.Close()
	})
	dsn, err := withSearchPath(base, schema)
	if err != nil {
		t.Fatalf("build test DSN: %v", err)
	}
	if err := storage.InitSchema(ctx, dsn); err != nil {
		t.Fatalf("initialize test schema: %v", err)
	}
	db, err := storage.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test schema: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return storage.NewStore(db), db, dsn
}

func randomSuffix(t testing.TB) string {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("random schema suffix: %v", err)
	}
	return hex.EncodeToString(b[:])
}

func withSearchPath(dsn, schema string) (string, error) {
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", err
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		return u.String(), nil
	}
	return dsn + " search_path=" + schema, nil
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// SeedProject creates the project row that asset/scan foreign keys reference.
func SeedProject(t testing.TB, store *storage.Store, id string) {
	t.Helper()
	if err := store.CreateProject(context.Background(), &asset.Project{ID: id, Name: id, CreatedAt: time.Now()}); err != nil {
		t.Fatalf("seed project %s: %v", id, err)
	}
}

// SeedScan creates a target set + running scan so asset/observation rows that
// carry scan_id (a foreign key) can be written.
func SeedScan(t testing.TB, store *storage.Store, projectID, scanID string) {
	t.Helper()
	SeedScanWithStage(t, store, projectID, scanID, "st-"+scanID)
}

// SeedScanWithStage is SeedScan with an explicit stage id.
func SeedScanWithStage(t testing.TB, store *storage.Store, projectID, scanID, stageID string) {
	t.Helper()
	ctx := context.Background()
	tsID := "ts-" + scanID
	if err := store.CreateTargetSet(ctx, &model.TargetSet{
		ID: tsID, ProjectID: projectID, Name: scanID, Origin: "inline", CreatedAt: time.Now(),
	}, nil); err != nil {
		t.Fatalf("seed target set %s: %v", tsID, err)
	}
	if err := store.CreateScan(ctx, &model.Scan{
		ID: scanID, ProjectID: projectID, TargetSetID: tsID,
		Pipeline: "test", Status: model.ScanRunning, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed scan %s: %v", scanID, err)
	}
	if err := store.CreateStage(ctx, &model.Stage{
		ID: stageID, ScanID: scanID, Name: "st", Capability: "test",
		Status: model.StageRunning, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed stage for %s: %v", scanID, err)
	}
}
