package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const systemTestSchemaVersion = 20

func newSystemTestService(t *testing.T) (*SystemService, string) {
	t.Helper()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "xlens.db")
	db, err := systemOpenSQLite(dbPath, false)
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
	db, err := systemOpenSQLite(path, false)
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

func TestSystemOnlineBackupIncludesWALAndSafePaths(t *testing.T) {
	svc, dbPath := newSystemTestService(t)
	ctx := context.Background()
	_, err := svc.db.Exec(`PRAGMA wal_autocheckpoint = 0`)
	require.NoError(t, err)
	_, err = svc.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	require.NoError(t, err)
	_, err = svc.db.Exec(`INSERT INTO system_test_value(value) VALUES('committed-only-in-wal')`)
	require.NoError(t, err)
	walInfo, err := os.Stat(dbPath + "-wal")
	require.NoError(t, err)
	require.Positive(t, walInfo.Size(), "test precondition: committed row must be in the WAL")

	backup, err := svc.CreateBackup(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, backup.Name)
	require.Positive(t, backup.Size)
	require.Len(t, backup.SHA256, 64)

	backupPath, err := svc.BackupPath(backup.Name)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(svc.dataDir, "backups", backup.Name), backupPath)
	mode, err := os.Stat(backupPath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), mode.Mode().Perm())
	dirMode, err := os.Stat(filepath.Dir(backupPath))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), dirMode.Mode().Perm())

	backupDB, err := systemOpenSQLite(backupPath, true)
	require.NoError(t, err)
	var value string
	require.NoError(t, backupDB.QueryRow(`SELECT value FROM system_test_value`).Scan(&value))
	require.NoError(t, backupDB.Close())
	require.Equal(t, "committed-only-in-wal", value)

	contents, err := os.ReadFile(backupPath)
	require.NoError(t, err)
	digest := sha256.Sum256(contents)
	listed, err := svc.ListBackups(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, backup.Name, listed[0].Name)
	require.Equal(t, int64(len(contents)), listed[0].Size)
	require.Equal(t, hex.EncodeToString(digest[:]), listed[0].SHA256)
	require.False(t, listed[0].CreatedAt.IsZero())

	for _, name := range []string{"../xlens.db", "subdir/backup.db", `/tmp/x.db`, `..\\xlens.db`, ".hidden.db", "backup.txt"} {
		_, err := svc.BackupPath(name)
		require.Error(t, err, name)
		require.True(t, IsValidation(err), name)
	}
	require.NoError(t, os.Symlink(dbPath, filepath.Join(svc.dataDir, "backups", "linked.db")))
	_, err = svc.BackupPath("linked.db")
	require.Error(t, err)
	listed, err = svc.ListBackups(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1, "symlink must not be listed")

	require.Error(t, svc.DeleteBackup(ctx, "../xlens.db"))
	_, err = os.Stat(dbPath)
	require.NoError(t, err, "path injection must not delete the live DB")
	require.NoError(t, svc.DeleteBackup(ctx, backup.Name))
	listed, err = svc.ListBackups(ctx)
	require.NoError(t, err)
	require.Empty(t, listed)
}

func TestSystemStageRestoreRejectsCorruptAndFutureSchema(t *testing.T) {
	svc, _ := newSystemTestService(t)
	ctx := context.Background()

	corrupt := append([]byte(nil), systemSQLiteHeader...)
	corrupt = append(corrupt, make([]byte, 4096)...)
	_, err := svc.StageRestore(ctx, bytes.NewReader(corrupt), int64(len(corrupt)))
	require.Error(t, err)
	require.True(t, IsValidation(err))
	pending, err := systemPendingRestores(filepath.Join(svc.dataDir, "restore-staging"))
	require.NoError(t, err)
	require.Empty(t, pending, "failed validation must remove the staged file")

	futurePath := filepath.Join(svc.dataDir, "future.db")
	createSystemCandidate(t, futurePath, systemTestSchemaVersion+1, "future")
	future, err := os.ReadFile(futurePath)
	require.NoError(t, err)
	_, err = svc.StageRestore(ctx, bytes.NewReader(future), int64(len(future)))
	require.Error(t, err)
	require.True(t, IsValidation(err))
	require.Contains(t, err.Error(), "newer than current schema")
	pending, err = systemPendingRestores(filepath.Join(svc.dataDir, "restore-staging"))
	require.NoError(t, err)
	require.Empty(t, pending)

	_, err = svc.StageRestore(ctx, bytes.NewReader(future[:20]), 21)
	require.Error(t, err)
	require.True(t, IsValidation(err), "Content-Length mismatch must be rejected")
}

func TestSystemStageAndApplyPendingRestore(t *testing.T) {
	svc, dbPath := newSystemTestService(t)
	ctx := context.Background()
	_, err := svc.db.Exec(`INSERT INTO system_test_value(value) VALUES('old')`)
	require.NoError(t, err)

	candidatePath := filepath.Join(svc.dataDir, "candidate.db")
	createSystemCandidate(t, candidatePath, systemTestSchemaVersion, "new")
	candidate, err := os.ReadFile(candidatePath)
	require.NoError(t, err)
	staged, err := svc.StageRestore(ctx, bytes.NewReader(candidate), int64(len(candidate)))
	require.NoError(t, err)
	require.True(t, staged.RestartRequired)
	require.Equal(t, int64(systemTestSchemaVersion), staged.SchemaVersion)
	_, err = uuid.Parse(staged.ID)
	require.NoError(t, err)

	// ApplyPendingRestore is a pre-pool startup operation.
	require.NoError(t, svc.db.Close())
	require.NoError(t, os.WriteFile(dbPath+"-wal", []byte("stale-wal"), 0o600))
	require.NoError(t, os.WriteFile(dbPath+"-shm", []byte("stale-shm"), 0o600))
	applied, err := ApplyPendingRestore(svc.dataDir, dbPath)
	require.NoError(t, err)
	require.True(t, applied)
	for _, suffix := range []string{"-wal", "-shm"} {
		_, err = os.Stat(dbPath + suffix)
		require.True(t, os.IsNotExist(err), suffix)
	}

	restoredDB, err := systemOpenSQLite(dbPath, true)
	require.NoError(t, err)
	var value string
	require.NoError(t, restoredDB.QueryRow(`SELECT value FROM system_test_value`).Scan(&value))
	require.NoError(t, restoredDB.Close())
	require.Equal(t, "new", value)

	backups, err := svc.ListBackups(ctx)
	require.NoError(t, err)
	require.Len(t, backups, 1, "the current DB must be backed up before replacement")
	preRestorePath, err := svc.BackupPath(backups[0].Name)
	require.NoError(t, err)
	preRestoreDB, err := systemOpenSQLite(preRestorePath, true)
	require.NoError(t, err)
	require.NoError(t, preRestoreDB.QueryRow(`SELECT value FROM system_test_value`).Scan(&value))
	require.NoError(t, preRestoreDB.Close())
	require.Equal(t, "old", value)
	pending, err := systemPendingRestores(filepath.Join(svc.dataDir, "restore-staging"))
	require.NoError(t, err)
	require.Empty(t, pending)

	applied, err = ApplyPendingRestore(svc.dataDir, dbPath)
	require.NoError(t, err)
	require.False(t, applied)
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
	require.Equal(t, 1, health.Jobs.Running)
	require.Equal(t, 1, health.Jobs.Failed)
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

func TestSystemVersionComparison(t *testing.T) {
	tests := []struct {
		left, right string
		want        int
		valid       bool
	}{
		{"1.2.3", "v1.2.4", -1, true},
		{"v1.2.3", "1.2.3", 0, true},
		{"1.2.3+build.1", "v1.2.3+build.2", 0, true},
		{"1.2.3-beta.2", "1.2.3-beta.11", -1, true},
		{"1.2.3", "1.2.3-rc.1", 1, true},
		{"v1.2", "1.2.0", 0, true},
		{"dev", "v99.0.0", 0, false},
		{"1.2.3.4", "1.2.3", 0, false},
	}
	for _, test := range tests {
		t.Run(fmt.Sprintf("%s__%s", test.left, test.right), func(t *testing.T) {
			got, valid := compareSystemVersions(test.left, test.right)
			require.Equal(t, test.valid, valid)
			if valid {
				require.Equal(t, test.want, got)
			}
		})
	}
}

func TestSystemCheckUpdate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "application/vnd.github+json", r.Header.Get("Accept"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
  "tag_name":"v1.3.0",
  "html_url":"https://github.com/xyuxu/XLens/releases/tag/v1.3.0",
  "body":"release notes",
  "published_at":"2026-11-01T02:03:04Z",
  "assets":[{"name":"xlens.tar.gz","size":1234,"content_type":"application/gzip","browser_download_url":"https://example.invalid/xlens.tar.gz"}]
}`))
	}))
	defer server.Close()

	svc := NewSystemService(nil, "", "", "1.2.3")
	svc.updateURL = server.URL
	svc.httpClient = server.Client()
	update, err := svc.CheckUpdate(context.Background())
	require.NoError(t, err)
	require.True(t, update.UpdateAvailable)
	require.Equal(t, "v1.3.0", update.LatestVersion)
	require.Equal(t, "release notes", update.Notes)
	require.Equal(t, time.Date(2026, 11, 1, 2, 3, 4, 0, time.UTC), update.PublishedAt)
	require.Len(t, update.Assets, 1)
	require.Equal(t, int64(1234), update.Assets[0].Size)

	for _, current := range []string{"dev", "1.2.3-dirty", "not-semver", "1.3.0"} {
		svc.version = current
		update, err = svc.CheckUpdate(context.Background())
		require.NoError(t, err)
		require.False(t, update.UpdateAvailable, current)
	}
}
