// Package storagetest provides isolated SQLite stores for tests.
//
// It replaces the hand-written in-memory double: tests now run against the real
// schema, so SQL-level behaviour (constraints, ordering, transactions) is what
// the suite actually verifies.
package storagetest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
)

// Open returns a migrated, per-test SQLite store. The database is a temp file
// (not :memory:) so concurrent connections in the pool see the same data.
func Open(t testing.TB) *storage.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	ctx := context.Background()
	if err := storage.Migrate(ctx, path); err != nil {
		t.Fatalf("migrate test db: %v", err)
	}
	db, err := storage.Connect(ctx, path)
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return storage.NewStore(db)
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
	// The default stage executors attach job outputs to.
	if err := store.CreateStage(ctx, &model.Stage{
		ID: stageID, ScanID: scanID, Name: "st", Capability: "test",
		Status: model.StageRunning, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed stage for %s: %v", scanID, err)
	}
}
