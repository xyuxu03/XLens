package storage_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestInitSchemaIsIdempotentAndComplete initializes the schema twice and
// asserts the full schema is present without any goose migration metadata or
// removed AI tables.
func TestInitSchemaIsIdempotentAndComplete(t *testing.T) {
	ctx := context.Background()
	_, db, dsn := storagetest.OpenWithDSN(t)
	require.NoError(t, storage.InitSchema(ctx, dsn), "re-running schema initialization must be harmless")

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
		"goose_db_version",
		"ai_endpoint_candidate_observation", "ai_endpoint_candidate", "ai_action",
		"ai_checkpoint", "ai_chat_message", "ai_insight", "ai_run",
		"ai_workflow_insight", "ai_workflow_action", "ai_workflow_run",
	} {
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1)`, table).Scan(&exists))
		require.False(t, exists, "table %s must not exist", table)
	}

	// The page-watch automation columns are part of the initial schema.
	for _, column := range []string{
		"next_run_at", "active_scan_id", "last_error", "last_attempt_at", "consecutive_failures",
	} {
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'page_watch' AND column_name = $1)`, column).Scan(&exists))
		require.True(t, exists, "page_watch.%s must exist", column)
	}
}

// TestInitSchemaPreservesExistingData proves initialization is non-destructive
// on an existing database and only seeds missing defaults.
func TestInitSchemaPreservesExistingData(t *testing.T) {
	ctx := context.Background()
	_, db, dsn := storagetest.OpenWithDSN(t)
	_, err := db.ExecContext(ctx, `UPDATE notification_state SET last_event_seq = 7 WHERE id = 'notify'`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('init.marker', 'present')`)
	require.NoError(t, err)

	require.NoError(t, storage.InitSchema(ctx, dsn))

	var seq int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT last_event_seq FROM notification_state WHERE id = 'notify'`).Scan(&seq))
	require.Equal(t, int64(7), seq, "re-initialization must not reset existing state")

	var value string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'init.marker'`).Scan(&value))
	require.Equal(t, "present", value, "existing settings must be preserved")
}

func TestInitSchemaRejectsEmptyOrSQLiteDSN(t *testing.T) {
	ctx := context.Background()
	require.Error(t, storage.InitSchema(ctx, ""))
	require.Error(t, storage.InitSchema(ctx, "/tmp/xlens.db"))
}
