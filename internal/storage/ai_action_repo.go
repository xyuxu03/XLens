package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

const maxAICheckpointBytes = 8 << 20

func (r *AIRepo) CreateAction(ctx context.Context, action *ai.Action) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO ai_action (id, run_id, project_id, round, capability, targets, rate, reason,
 evidence_refs, status, recon_run_id, result_summary, error, dedupe_key, interrupt_id,
 user_id, tool_name, tool_args, preview, version, created_at, decided_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		action.ID, action.RunID, action.ProjectID, action.Round, action.Capability, mustJSON(action.Targets),
		action.Rate, action.Reason, mustJSON(action.EvidenceRefs), action.Status, action.ReconRunID,
		rawJSON(action.ResultSummary), action.Error, action.DedupeKey, action.InterruptID,
		action.UserID, action.ToolName, rawJSON(action.ToolArgs), rawJSON(action.Preview), action.Version,
		formatTime(action.CreatedAt), nullableTime(action.DecidedAt), nullableTime(action.FinishedAt))
	return mapPolicyWriteError(err)
}

const aiActionSelect = `SELECT id, run_id, project_id, round, capability, targets, rate, reason,
 evidence_refs, status, recon_run_id, result_summary, error, dedupe_key, interrupt_id,
 user_id, tool_name, tool_args, preview, version, created_at, decided_at, finished_at FROM ai_action`

func scanAIAction(row interface{ Scan(...any) error }) (*ai.Action, error) {
	var action ai.Action
	var targets, refs, summary, toolArgs, preview, created []byte
	var decided, finished sql.NullString
	if err := row.Scan(&action.ID, &action.RunID, &action.ProjectID, &action.Round, &action.Capability,
		&targets, &action.Rate, &action.Reason, &refs, &action.Status, &action.ReconRunID, &summary,
		&action.Error, &action.DedupeKey, &action.InterruptID, &action.UserID, &action.ToolName,
		&toolArgs, &preview, &action.Version, &created, &decided, &finished); err != nil {
		return nil, err
	}
	action.Targets = stringSlice(targets)
	action.EvidenceRefs = stringSlice(refs)
	action.ResultSummary = summary
	action.ToolArgs, action.Preview = toolArgs, preview
	action.CreatedAt = parseTime(created)
	action.DecidedAt = scanTimePtr(decided)
	action.FinishedAt = scanTimePtr(finished)
	return &action, nil
}

func (r *AIRepo) GetAction(ctx context.Context, id string) (*ai.Action, error) {
	action, err := scanAIAction(r.db.QueryRowContext(ctx, aiActionSelect+" WHERE id = ?", id))
	if isNoRows(err) {
		return nil, model.ErrNotFound
	}
	return action, err
}

func (r *AIRepo) UpdateAction(ctx context.Context, action *ai.Action) error {
	result, err := r.db.ExecContext(ctx, `UPDATE ai_action SET status=?, recon_run_id=?, result_summary=?,
 error=?, interrupt_id=?, decided_at=?, finished_at=?, version=version+1 WHERE id=? AND version=?`, action.Status, action.ReconRunID,
		rawJSON(action.ResultSummary), action.Error, action.InterruptID, nullableTime(action.DecidedAt),
		nullableTime(action.FinishedAt), action.ID, action.Version)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return model.ErrConflict
	}
	action.Version++
	return nil
}

// ClaimAction is a no-op state transition guarded by proposed+version. It
// elects exactly one approval consumer before any model resume or tool write.
func (r *AIRepo) ClaimAction(ctx context.Context, action *ai.Action) error {
	result, err := r.db.ExecContext(ctx, `UPDATE ai_action SET version=version+1 WHERE id=? AND version=? AND status=?`,
		action.ID, action.Version, ai.ActionProposed)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return model.ErrConflict
	}
	action.Version++
	return nil
}

func (r *AIRepo) ListActions(ctx context.Context, q ai.ActionQuery) ([]*ai.Action, error) {
	var where []string
	var args []any
	if q.RunID != "" {
		where, args = append(where, "run_id = ?"), append(args, q.RunID)
	}
	if q.ProjectID != "" {
		where, args = append(where, "project_id = ?"), append(args, q.ProjectID)
	}
	if q.Status != "" {
		where, args = append(where, "status = ?"), append(args, q.Status)
	}
	query := aiActionSelect
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY created_at, rowid LIMIT ? OFFSET ?"
	args = append(args, q.Limit, q.Offset)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(rows *sql.Rows) (*ai.Action, error) { return scanAIAction(rows) })
}

func (r *AIRepo) FindActionByDedupeKey(ctx context.Context, projectID, key string) (*ai.Action, error) {
	action, err := scanAIAction(r.db.QueryRowContext(ctx, aiActionSelect+" WHERE project_id=? AND dedupe_key=?",
		projectID, key))
	if isNoRows(err) {
		return nil, nil
	}
	return action, err
}

// RecoverChatActions never replays an approved external write. Such writes are
// synchronous; an interrupted durable state is failed explicitly instead.
func (r *AIRepo) RecoverChatActions(ctx context.Context) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := formatTime(nowUTC())
	if _, err := tx.ExecContext(ctx, `UPDATE ai_action SET status=?, error=?, finished_at=?, version=version+1
 WHERE capability='chat_tool' AND status IN (?, ?)`, ai.ActionFailed, "interrupted after process restart; not replayed", now,
		ai.ActionApproved, ai.ActionRunning); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_action SET status=?, error=?, finished_at=?, version=version+1
 WHERE status=? AND EXISTS (SELECT 1 FROM ai_run r WHERE r.id=ai_action.run_id AND r.status IN (?, ?, ?, ?))`,
		ai.ActionCancelled, "owning run reached a terminal state", now, ai.ActionProposed,
		ai.RunCancelled, ai.RunFailed, ai.RunInterrupted, ai.RunCompleted); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_run SET status=?, error=?, finished_at=?, version=version+1
 WHERE kind=? AND (status=? OR (status=? AND NOT EXISTS (
   SELECT 1 FROM ai_action a WHERE a.run_id=ai_run.id AND a.status=?)))`,
		ai.RunInterrupted, "interrupted after process restart", now, ai.ChatKind,
		ai.RunWaitingAction, ai.RunWaitingApproval, ai.ActionProposed); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *AIRepo) Get(ctx context.Context, checkpointID string) ([]byte, bool, error) {
	var payload []byte
	err := r.db.QueryRowContext(ctx, "SELECT payload FROM ai_checkpoint WHERE id=?", checkpointID).Scan(&payload)
	if isNoRows(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get ai checkpoint: %w", err)
	}
	return payload, true, nil
}

func (r *AIRepo) Set(ctx context.Context, checkpointID string, payload []byte) error {
	if len(payload) > maxAICheckpointBytes {
		return fmt.Errorf("ai checkpoint exceeds %d bytes", maxAICheckpointBytes)
	}
	now := formatTime(nowUTC())
	_, err := r.db.ExecContext(ctx, `INSERT INTO ai_checkpoint (id, payload, created_at, updated_at)
 VALUES (?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload, updated_at=excluded.updated_at`,
		checkpointID, payload, now, now)
	return mapPolicyWriteError(err)
}

func (r *AIRepo) Delete(ctx context.Context, checkpointID string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM ai_checkpoint WHERE id=?", checkpointID)
	return err
}

var _ ai.CheckpointStore = (*AIRepo)(nil)
