package storage_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestBackupRestoreRoundTrip is the real recovery acceptance test: create two
// disposable databases, initialize and seed the source, pg_dump it, pg_restore it
// into the target, then verify representative rows and that Migrate/Connect
// still work on the recovered database.
func TestBackupRestoreRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("pg_dump"); err != nil {
		t.Skip("pg_dump is not installed; restore integration test skipped")
	}
	if _, err := exec.LookPath("pg_restore"); err != nil {
		t.Skip("pg_restore is not installed; restore integration test skipped")
	}
	base := storagetest.DSN(t)
	ctx := context.Background()
	admin, err := sql.Open("pgx", base)
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close() })

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	srcName := "xlens_rt_src_" + suffix
	dstName := "xlens_rt_dst_" + suffix
	createRestoreDatabase(t, admin, srcName)
	createRestoreDatabase(t, admin, dstName)
	t.Cleanup(func() {
		dropRestoreDatabase(t, admin, dstName)
		dropRestoreDatabase(t, admin, srcName)
	})
	srcDSN := dsnWithDatabase(t, base, srcName)
	dstDSN := dsnWithDatabase(t, base, dstName)

	require.NoError(t, storage.InitSchema(ctx, srcDSN))
	src, err := storage.Connect(ctx, srcDSN)
	require.NoError(t, err)
	t.Cleanup(func() { _ = src.Close() })
	srcStore := storage.NewStore(src)

	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, srcStore.CreateProject(ctx, &asset.Project{ID: "p_restore", Name: "restore", CreatedAt: now}))
	require.NoError(t, srcStore.CreateTargetSet(ctx, &model.TargetSet{
		ID: "ts_restore", ProjectID: "p_restore", Name: "targets", Origin: "inline", CreatedAt: now,
	}, nil))
	require.NoError(t, srcStore.CreateScan(ctx, &model.Scan{
		ID: "sc_restore", ProjectID: "p_restore", TargetSetID: "ts_restore",
		Pipeline: "dns", Status: model.ScanCompleted, CreatedAt: now,
	}))
	require.NoError(t, srcStore.UpsertAsset(ctx, &asset.Asset{
		ID: "a_restore", ProjectID: "p_restore", Type: asset.TypeDomain, Value: "restore.example.com",
		Attrs: map[string]any{"severity": "high", "source": "integration"},
		Tags:  []string{"prod", "restore"}, Source: "integration", FirstSeen: now, LastSeen: now,
	}))
	eventSeq, err := srcStore.AppendEvent(ctx, &model.ScanEvent{
		ScanID: "sc_restore", Type: "asset_discovered",
		Payload: map[string]any{"asset_id": "a_restore"}, CreatedAt: now,
	})
	require.NoError(t, err)
	require.Positive(t, eventSeq)
	require.NoError(t, srcStore.SetSetting(ctx, "restore.marker", "present"))

	dumpPath := fmt.Sprintf("%s/restore-%d.dump", t.TempDir(), time.Now().UnixNano())
	require.NoError(t, storage.Backup(ctx, srcDSN, dumpPath))
	_, err = storage.RestoreOffline(ctx, dstDSN, dumpPath)
	require.NoError(t, err)

	// Recovery must remain a normal XLens database: schema initialization is
	// idempotent and the connection self-check (read-write capability) still
	// succeeds.
	require.NoError(t, storage.InitSchema(ctx, dstDSN))
	dst, err := storage.Connect(ctx, dstDSN)
	require.NoError(t, err)
	t.Cleanup(func() { _ = dst.Close() })
	dstStore := storage.NewStore(dst)

	project, err := dstStore.GetProject(ctx, "p_restore")
	require.NoError(t, err)
	require.Equal(t, "restore", project.Name)

	scan, err := dstStore.GetScan(ctx, "sc_restore")
	require.NoError(t, err)
	require.Equal(t, model.ScanCompleted, scan.Status)

	gotAsset, err := dstStore.GetAsset(ctx, "a_restore")
	require.NoError(t, err)
	require.Equal(t, "restore.example.com", gotAsset.Value)
	require.Equal(t, "high", gotAsset.Attrs["severity"])
	require.ElementsMatch(t, []string{"prod", "restore"}, gotAsset.Tags)

	events, err := dstStore.ListEvents(ctx, "sc_restore", 0, 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, eventSeq, events[0].Seq)
	require.Equal(t, "asset_discovered", events[0].Type)
	require.Equal(t, map[string]any{"asset_id": "a_restore"}, events[0].Payload)

	setting, ok, err := dstStore.GetSetting(ctx, "restore.marker")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "present", setting)

	var scans, assets, observations int
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT COUNT(*) FROM scan`).Scan(&scans))
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT COUNT(*) FROM asset`).Scan(&assets))
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT COUNT(*) FROM observation`).Scan(&observations))
	require.Equal(t, 1, scans)
	require.Equal(t, 1, assets)
	require.Zero(t, observations)
}

func createRestoreDatabase(t *testing.T, admin *sql.DB, name string) {
	t.Helper()
	if _, err := admin.ExecContext(context.Background(), "CREATE DATABASE "+quoteSQLIdent(name)); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42501" {
			t.Skipf("test database user cannot create databases; restore integration test skipped: %v", err)
		}
		t.Fatalf("create test database %s: %v", name, err)
	}
}

func dropRestoreDatabase(t *testing.T, admin *sql.DB, name string) {
	t.Helper()
	_, err := admin.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+quoteSQLIdent(name)+" WITH (FORCE)")
	if err != nil {
		t.Logf("drop test database %s: %v", name, err)
	}
}

func dsnWithDatabase(t *testing.T, dsn, database string) string {
	t.Helper()
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		require.NoError(t, err)
		u.Path = "/" + database
		return u.String()
	}
	kept := make([]string, 0, 8)
	for _, field := range strings.Fields(dsn) {
		if strings.HasPrefix(field, "dbname=") {
			continue
		}
		kept = append(kept, field)
	}
	return strings.Join(append(kept, "dbname="+database), " ")
}

func quoteSQLIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
