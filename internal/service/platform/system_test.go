package platform

import (
	"context"
	"database/sql"

	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

const systemTestSchemaVersion = 20

func newSystemTestService(t *testing.T) (*SystemService, string) {
	t.Helper()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "xlens.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = db.Exec(`
CREATE TABLE goose_db_version (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  version_id INTEGER NOT NULL,
  is_applied INTEGER NOT NULL,
  tstamp TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE scan (id TEXT PRIMARY KEY, status TEXT NOT NULL);
CREATE TABLE job (id TEXT PRIMARY KEY, status TEXT NOT NULL);
CREATE TABLE system_test_value (value TEXT NOT NULL);
`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO goose_db_version(version_id, is_applied) VALUES(?, 1)`, systemTestSchemaVersion)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewSystemService(db, dbPath, dataDir, "1.2.3"), dbPath
}

func createSystemCandidate(t *testing.T, path string, schemaVersion int, value string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec(`
CREATE TABLE goose_db_version (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  version_id INTEGER NOT NULL,
  is_applied INTEGER NOT NULL,
  tstamp TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE system_test_value (value TEXT NOT NULL);
`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO goose_db_version(version_id, is_applied) VALUES(?, 1)`, schemaVersion)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO system_test_value(value) VALUES(?)`, value)
	require.NoError(t, err)
	require.NoError(t, db.Close())
}

func TestSystemHealthAndVersion(t *testing.T) {
	svc, _ := newSystemTestService(t)
	svc.WithVulnConfigured(true)
	ctx := context.Background()
	for _, status := range []string{"running", "completed", "paused"} {
		_, err := svc.db.Exec(`INSERT INTO scan(id, status) VALUES(?, ?)`, "scan-"+status, status)
		require.NoError(t, err)
	}
	for _, status := range []string{"queued", "running", "failed", "dead", "leased"} {
		_, err := svc.db.Exec(`INSERT INTO job(id, status) VALUES(?, ?)`, "job-"+status, status)
		require.NoError(t, err)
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

	version, err := svc.Version(ctx)
	require.NoError(t, err)
	require.Equal(t, "1.2.3", version.Version)
	require.Equal(t, runtime.Version(), version.GoVersion)
	require.Equal(t, runtime.GOOS, version.GOOS)
	require.Equal(t, runtime.GOARCH, version.GOARCH)
	require.Equal(t, int64(systemTestSchemaVersion), version.SchemaVersion)
}
