package storage_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestMigrationsAreIdempotentAndComplete runs the real PostgreSQL migration
// set twice and asserts the final schema is present and AI tables — both the
// legacy names and the dropped AI workflow tables — are absent. There is no
// SQLite baseline to upgrade from.
func TestMigrationsAreIdempotentAndComplete(t *testing.T) {
	ctx := context.Background()
	_, db, dsn := storagetest.OpenWithDSN(t)
	require.NoError(t, storage.Migrate(ctx, dsn), "running the migration set twice must be harmless")

	var version int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied = true`).Scan(&version))
	require.GreaterOrEqual(t, version, int64(8))

	for _, table := range []string{
		"project", "asset", "edge", "endpoint", "target_set", "target",
		"scan_policy", "scan", "scan_stage", "job", "observation", "scan_event",
		"stage_output", "stage_cursor", "xlens_user", "xlens_mcp_token",
		"scan_schedule", "notification_channel", "notification_state",
		"xlens_audit_log", "settings", "proxy", "fingerprint_rule", "cdn_rule",
		"finding_suppression", "scan_batch", "asset_change", "icp_task", "intel_monitor",
		"intel_result", "intel_run", "notification_delivery",
		"page_watch", "page_observation", "content_blob", "finding_triage",
		"sensitive_rule", "sensitive_rule_override",
		"dictionary_entry", "dictionary_state",
	} {
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1)`, table).Scan(&exists),
			"table %s", table)
		require.True(t, exists, "table %s must exist", table)
	}

	for _, table := range []string{
		"ai_endpoint_candidate_observation", "ai_endpoint_candidate", "ai_action",
		"ai_checkpoint", "ai_chat_message", "ai_insight", "ai_run",
		"ai_workflow_insight", "ai_workflow_action", "ai_workflow_run",
	} {
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1)`, table).Scan(&exists))
		require.False(t, exists, "AI table %s must not exist", table)
	}
}

func TestDropLegacyAIMigrationHandlesForeignKeys(t *testing.T) {
	ctx := context.Background()
	_, db, dsn := storagetest.OpenWithDSN(t)

	// Recreate the legacy dependency chain after the initial migration, then
	// mark 0005 and the later migrations pending so Migrate exercises the
	// real upgrade path. In particular, candidate observations must be
	// dropped before candidates, 0006 must build the AI workflow tables
	// after the legacy names are gone, 0007 must follow cleanly, and 0008
	// must drop the AI workflow tables again in FK-safe order.
	// Remove the later migrations' results as well as their goose markers so
	// the replayed migrations actually reconstruct the tables (0005 removes
	// the legacy dependency chain, 0006 rebuilds the AI workflow tables,
	// 0007 rebuilds the dictionary store, 0008 re-drops the AI workflow
	// tables and the ai.runtime setting).
	for _, table := range []string{"ai_workflow_insight", "ai_workflow_action", "ai_workflow_run", "dictionary_entry", "dictionary_state"} {
		_, err := db.ExecContext(ctx, "DROP TABLE IF EXISTS "+table)
		require.NoError(t, err)
	}
	for _, stmt := range []string{
		`CREATE TABLE ai_run (id TEXT PRIMARY KEY)`,
		`CREATE TABLE ai_insight (id TEXT PRIMARY KEY, run_id TEXT REFERENCES ai_run(id))`,
		`CREATE TABLE ai_action (id TEXT PRIMARY KEY, insight_id TEXT REFERENCES ai_insight(id))`,
		`CREATE TABLE ai_checkpoint (id TEXT PRIMARY KEY, run_id TEXT REFERENCES ai_run(id))`,
		`CREATE TABLE ai_chat_message (id TEXT PRIMARY KEY, run_id TEXT REFERENCES ai_run(id))`,
		`CREATE TABLE ai_endpoint_candidate (id TEXT PRIMARY KEY, run_id TEXT REFERENCES ai_run(id))`,
		`CREATE TABLE ai_endpoint_candidate_observation (candidate_id TEXT PRIMARY KEY REFERENCES ai_endpoint_candidate(id))`,
		`INSERT INTO settings (key, value) VALUES ('ai.runtime', '{}') ON CONFLICT (key) DO NOTHING`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
	_, err := db.ExecContext(ctx, `DELETE FROM goose_db_version WHERE version_id IN (5, 6, 7, 8)`)
	require.NoError(t, err)
	require.NoError(t, storage.Migrate(ctx, dsn))

	for _, table := range []string{
		"ai_endpoint_candidate_observation", "ai_endpoint_candidate", "ai_action",
		"ai_checkpoint", "ai_chat_message", "ai_insight", "ai_run",
	} {
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1)`, table).Scan(&exists))
		require.False(t, exists, "legacy AI table %s must be dropped", table)
	}
	for _, table := range []string{"ai_workflow_run", "ai_workflow_action", "ai_workflow_insight"} {
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1)`, table).Scan(&exists))
		require.False(t, exists, "AI workflow table %s must be dropped by migration 0008", table)
	}
	var runtimeRows int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM settings WHERE key = 'ai.runtime'`).Scan(&runtimeRows))
	require.Zero(t, runtimeRows, "migration 0008 must delete the ai.runtime settings row")
	for _, table := range []string{"dictionary_entry", "dictionary_state"} {
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1)`, table).Scan(&exists))
		require.True(t, exists, "dictionary table %s must exist after migration 0007", table)
	}
}

func TestMigrateRejectsEmptyOrSQLiteDSN(t *testing.T) {
	ctx := context.Background()
	require.Error(t, storage.Migrate(ctx, ""))
	require.Error(t, storage.Migrate(ctx, "/tmp/xlens.db"))
}
