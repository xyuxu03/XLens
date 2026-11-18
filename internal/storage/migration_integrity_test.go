package storage

import (
	"context"
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
)

func TestIntegrityMigrationsUpgradeVersion30AndAreIdempotent(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	legacyDir := filepath.Join(root, "legacy")
	require.NoError(t, os.Mkdir(legacyDir, 0o700))
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	require.NoError(t, err)
	for _, entry := range entries {
		if entry.Name()[:4] > "0030" {
			continue
		}
		content, err := fs.ReadFile(migrationsFS, "migrations/"+entry.Name())
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(legacyDir, entry.Name()), content, 0o600))
	}
	path := filepath.Join(root, "upgrade.db")
	db, err := sql.Open("sqlite", buildDSN(path))
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, os.DirFS(legacyDir))
	require.NoError(t, err)
	_, err = provider.Up(ctx)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	require.NoError(t, Migrate(ctx, path))
	require.NoError(t, Migrate(ctx, path), "running the complete migration set twice must be harmless")
	db, err = Connect(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	for table, column := range map[string]string{
		"job":          "lease_token",
		"ai_run":       "version",
		"ai_action":    "tool_name",
		"xlens_user":   "session_version",
		"stage_output": "producer_seq",
	} {
		var count int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&count))
		require.Equal(t, 1, count, "%s.%s must exist after upgrading version 30", table, column)
	}
	for _, table := range []string{"ai_endpoint_candidate_observation", "notification_delivery"} {
		var count int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count))
		require.Equal(t, 1, count)
	}
}
