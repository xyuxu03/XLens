package storage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConnectMergesRequiredPragmasIntoDSN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "custom.db")
	dsn := path + "?mode=rwc&cache=shared&_pragma=foreign_keys(0)&_pragma=busy_timeout(1)"
	merged := buildDSN(dsn)
	require.Contains(t, merged, "cache=shared")
	require.NotContains(t, merged, "foreign_keys%280%29")
	require.Equal(t, 1, strings.Count(merged, "foreign_keys%281%29"))

	db, err := Connect(context.Background(), dsn)
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, verifySQLitePragmas(context.Background(), db, dsn))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Zero(t, info.Mode().Perm()&0o077)
}

func TestProgramCreatedDatabaseIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.db")
	db, err := Connect(context.Background(), path)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Zero(t, info.Mode().Perm()&0o077)
}

func TestBackupAndStagedRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "source.db")
	require.NoError(t, Migrate(ctx, sourcePath))
	db, err := Connect(ctx, sourcePath)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `CREATE TABLE restore_marker(value TEXT NOT NULL)`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO restore_marker(value) VALUES('from-backup')`)
	require.NoError(t, err)

	backupPath := filepath.Join(dir, "backups", "xlens.db")
	require.NoError(t, Backup(ctx, db, backupPath))
	info, err := os.Stat(backupPath)
	require.NoError(t, err)
	require.Zero(t, info.Mode().Perm()&0o077)
	_, err = db.ExecContext(ctx, `UPDATE restore_marker SET value='after-backup'`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	livePath := filepath.Join(dir, "live.db")
	require.NoError(t, Migrate(ctx, livePath))
	live, err := Connect(ctx, livePath)
	require.NoError(t, err)
	_, err = live.ExecContext(ctx, `CREATE TABLE restore_marker(value TEXT NOT NULL)`)
	require.NoError(t, err)
	_, err = live.ExecContext(ctx, `INSERT INTO restore_marker(value) VALUES('old-live')`)
	require.NoError(t, err)
	require.NoError(t, live.Close())

	rollback, err := RestoreOffline(ctx, livePath, backupPath)
	require.NoError(t, err)
	require.NotEmpty(t, rollback)
	require.FileExists(t, rollback)
	restored, err := Connect(ctx, livePath)
	require.NoError(t, err)
	defer restored.Close()
	var marker string
	require.NoError(t, restored.QueryRowContext(ctx, `SELECT value FROM restore_marker`).Scan(&marker))
	require.Equal(t, "from-backup", marker)
	require.NoError(t, QuickCheck(ctx, restored))
}
