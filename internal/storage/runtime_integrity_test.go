package storage_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestConnectRejectsSQLitePath(t *testing.T) {
	_, err := storage.Connect(context.Background(), filepath.Join(t.TempDir(), "xlens.db"))
	require.ErrorContains(t, err, "PostgreSQL")
	_, err = storage.Connect(context.Background(), "")
	require.ErrorContains(t, err, "database is not configured")
}

func TestBackupCreatesVerifiedPrivateArchive(t *testing.T) {
	if _, err := exec.LookPath("pg_dump"); err != nil {
		t.Skip("pg_dump is not installed; backup integration test skipped")
	}
	if _, err := exec.LookPath("pg_restore"); err != nil {
		t.Skip("pg_restore is not installed; backup integration test skipped")
	}
	_, db, dsn := storagetest.OpenWithDSN(t)
	require.NoError(t, db.PingContext(context.Background()))

	destination := filepath.Join(t.TempDir(), "backups", "xlens.dump")
	require.NoError(t, storage.Backup(context.Background(), dsn, destination))
	info, err := os.Stat(destination)
	require.NoError(t, err)
	require.Zero(t, info.Mode().Perm()&0o077, "backup must be private")
	require.Positive(t, info.Size())

	// A second backup to the same path must not overwrite the first.
	require.Error(t, storage.Backup(context.Background(), dsn, destination))
}

func TestRestoreRejectsMissingSource(t *testing.T) {
	_, err := storage.RestoreOffline(context.Background(), "postgres://xlens@127.0.0.1:1/xlens", filepath.Join(t.TempDir(), "missing.dump"))
	require.ErrorContains(t, err, "restore source")
}

func TestRestoreRejectsSQLiteDSN(t *testing.T) {
	_, err := storage.RestoreOffline(context.Background(), "/tmp/xlens.db", "/tmp/whatever.dump")
	require.ErrorContains(t, err, "PostgreSQL")
}
