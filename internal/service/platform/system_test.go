package platform

import (
	"context"
	"database/sql"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// newSystemTestService builds the system service over a real migrated
// PostgreSQL test store and seeds one project + scan + stage so raw job
// rows can be inserted for the health counters.
func newSystemTestService(t *testing.T) (*SystemService, *sql.DB) {
	t.Helper()
	store, db := storagetest.OpenWithDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "sys", CreatedAt: now}))
	require.NoError(t, store.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts1", ProjectID: "p1", Name: "sys", Origin: "inline", CreatedAt: now},
		nil,
		&model.Scan{ID: "scan-sys", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "dns", Status: model.ScanCompleted, CreatedAt: now},
		[]*model.Stage{{ID: "st1", ScanID: "scan-sys", Name: "resolve", Capability: "resolve", Status: model.StageDone, CreatedAt: now}},
	))
	dataDir := t.TempDir()
	svc := NewSystemService(db, filepath.Join(dataDir, "xlens.db"), dataDir, "1.2.3")
	t.Cleanup(func() { _ = db.Close() })
	return svc, db
}

func insertJob(t *testing.T, db *sql.DB, id, status string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO job (id, dedup_key, scan_id, stage_id, capability, status, created_at)
VALUES ($1, 'sys-`+id+`', 'scan-sys', 'st1', 'resolve', $2, $3)`, id, status, time.Now().UTC().Format(time.RFC3339Nano))
	require.NoError(t, err)
}

func TestSystemHealthAndVersion(t *testing.T) {
	svc, db := newSystemTestService(t)
	svc.WithVulnConfigured(true)
	ctx := context.Background()
	_, err := db.Exec(`UPDATE scan SET status = 'running' WHERE id = 'scan-sys'`)
	require.NoError(t, err)

	for _, status := range []string{"queued", "leased", "running", "failed", "dead"} {
		insertJob(t, db, "job-"+status, status)
	}

	health, err := svc.Health(ctx)
	require.NoError(t, err)
	require.Equal(t, "1.2.3", health.Version)
	require.True(t, health.DB.OK)
	require.GreaterOrEqual(t, health.DB.LatencyMS, float64(0))
	require.Equal(t, 1, health.Scans.Active)
	require.Equal(t, 1, health.Jobs.Queued)
	require.Equal(t, 2, health.Jobs.Running, "leased and running are both active execution")
	require.Equal(t, 2, health.Jobs.Failed, "failed and dead are retained terminal failures")
	require.Positive(t, health.Goroutines)
	require.Positive(t, health.Memory.AllocBytes)
	require.True(t, health.VulnConfigured)
	if runtime.GOOS == "linux" {
		require.NotNil(t, health.Disk)
		require.Positive(t, health.Disk.AvailableBytes)
	}

	// The schema version must mirror the live goose migration state.
	var liveVersion int64
	require.NoError(t, db.QueryRowContext(ctx, `
SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied = TRUE`).Scan(&liveVersion))
	version, err := svc.Version(ctx)
	require.NoError(t, err)
	require.Equal(t, "1.2.3", version.Version)
	require.Equal(t, runtime.Version(), version.GoVersion)
	require.Equal(t, runtime.GOOS, version.GOOS)
	require.Equal(t, runtime.GOARCH, version.GOARCH)
	require.Equal(t, liveVersion, version.SchemaVersion)
}
