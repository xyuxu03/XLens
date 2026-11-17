package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// AIRepo persists optional AI runs and insights without widening the scanner
// store contract. Versioned updates provide optimistic concurrency across API
// handlers, model workers and recovery.
type AIRepo struct{ db *sql.DB }

func NewAIRepo(db *sql.DB) *AIRepo { return &AIRepo{db: db} }

func (r *AIRepo) CreateRun(ctx context.Context, run *ai.Run) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO ai_run (id, project_id, scan_id, asset_id, kind, mode, status, provider, model,
 prompt_version, action_round, summary, model_calls, input_tokens, output_tokens, cache_hit, error,
 user_id, token_usage_source, version, created_at, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.ProjectID, run.ScanID, run.AssetID, run.Kind, run.Mode, run.Status, run.Provider, run.Model,
		run.PromptVersion, run.ActionRound, run.Summary, run.ModelCalls, run.InputTokens, run.OutputTokens, run.CacheHit, run.Error,
		run.UserID, run.TokenUsageSource, run.Version, formatTime(run.CreatedAt), nullableTime(run.StartedAt), nullableTime(run.FinishedAt))
	return err
}

const aiRunSelect = `SELECT id, project_id, scan_id, asset_id, kind, mode, status, provider, model,
 prompt_version, action_round, summary, model_calls, input_tokens, output_tokens, cache_hit, error,
 user_id, token_usage_source, version, created_at, started_at, finished_at FROM ai_run`

func scanAIRun(row interface{ Scan(...any) error }) (*ai.Run, error) {
	var run ai.Run
	var started, finished sql.NullString
	var created []byte
	if err := row.Scan(&run.ID, &run.ProjectID, &run.ScanID, &run.AssetID, &run.Kind, &run.Mode, &run.Status,
		&run.Provider, &run.Model, &run.PromptVersion, &run.ActionRound, &run.Summary, &run.ModelCalls, &run.InputTokens,
		&run.OutputTokens, &run.CacheHit, &run.Error, &run.UserID, &run.TokenUsageSource, &run.Version, &created, &started, &finished); err != nil {
		return nil, err
	}
	run.CreatedAt = parseTime(created)
	run.StartedAt, run.FinishedAt = scanTimePtr(started), scanTimePtr(finished)
	return &run, nil
}

func (r *AIRepo) GetRun(ctx context.Context, id string) (*ai.Run, error) {
	run, err := scanAIRun(r.db.QueryRowContext(ctx, aiRunSelect+" WHERE id = ?", id))
	if isNoRows(err) {
		return nil, model.ErrNotFound
	}
	return run, err
}

type sqlExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func updateAIRun(ctx context.Context, exec sqlExecer, run *ai.Run) error {
	result, err := exec.ExecContext(ctx, `UPDATE ai_run SET status=?, action_round=?, summary=?, model_calls=?, input_tokens=?,
 output_tokens=?, cache_hit=?, error=?, token_usage_source=?, started_at=?, finished_at=?, version=version+1
 WHERE id=? AND version=?`,
		run.Status, run.ActionRound, run.Summary, run.ModelCalls, run.InputTokens, run.OutputTokens, run.CacheHit, run.Error,
		run.TokenUsageSource, nullableTime(run.StartedAt), nullableTime(run.FinishedAt), run.ID, run.Version)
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
	run.Version++
	return nil
}

func (r *AIRepo) UpdateRun(ctx context.Context, run *ai.Run) error {
	return updateAIRun(ctx, r.db, run)
}

func (r *AIRepo) ListRuns(ctx context.Context, q ai.RunQuery) ([]*ai.Run, error) {
	var where []string
	var args []any
	if q.ProjectID != "" {
		where, args = append(where, "project_id = ?"), append(args, q.ProjectID)
	}
	if q.AssetID != "" {
		where, args = append(where, "asset_id = ?"), append(args, q.AssetID)
	}
	sqlStr := aiRunSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?"
	args = append(args, q.Limit, q.Offset)
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(rows *sql.Rows) (*ai.Run, error) { return scanAIRun(rows) })
}

// RecoverRuns marks process-owned active runs interrupted. Waiting states are
// durable and deliberately left for their approval/action recovery paths.
func (r *AIRepo) RecoverRuns(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `UPDATE ai_run SET status=?, error=?, finished_at=?, version=version+1
 WHERE status IN (?, ?)`, ai.RunInterrupted, "interrupted after process restart", formatTime(nowUTC()), ai.RunPending, ai.RunRunning)
	return err
}

func insertAIInsight(ctx context.Context, exec sqlExecer, in *ai.Insight) error {
	_, err := exec.ExecContext(ctx, `
INSERT INTO ai_insight (id, run_id, project_id, asset_id, kind, summary, labels,
 confidence, verification, evidence_refs, payload, provider, model, prompt_version,
 evidence_hash, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.ID, in.RunID, in.ProjectID, in.AssetID, in.Kind, in.Summary, mustJSON(in.Labels),
		in.Confidence, in.Verification, mustJSON(in.EvidenceRefs), rawJSON(in.Payload),
		in.Provider, in.Model, in.PromptVersion, in.EvidenceHash, formatTime(in.CreatedAt))
	return err
}

func (r *AIRepo) CreateInsight(ctx context.Context, in *ai.Insight) error {
	return insertAIInsight(ctx, r.db, in)
}

const aiInsightSelect = `SELECT id, run_id, project_id, asset_id, kind, summary, labels,
 confidence, verification, evidence_refs, payload, provider, model, prompt_version,
 evidence_hash, created_at FROM ai_insight`

func scanAIInsight(row interface{ Scan(...any) error }) (*ai.Insight, error) {
	var in ai.Insight
	var labels, refs, payload, created []byte
	if err := row.Scan(&in.ID, &in.RunID, &in.ProjectID, &in.AssetID, &in.Kind, &in.Summary,
		&labels, &in.Confidence, &in.Verification, &refs, &payload, &in.Provider, &in.Model,
		&in.PromptVersion, &in.EvidenceHash, &created); err != nil {
		return nil, err
	}
	in.CreatedAt = parseTime(created)
	in.Labels, in.EvidenceRefs, in.Payload = stringSlice(labels), stringSlice(refs), payload
	return &in, nil
}

func (r *AIRepo) GetInsight(ctx context.Context, id string) (*ai.Insight, error) {
	in, err := scanAIInsight(r.db.QueryRowContext(ctx, aiInsightSelect+" WHERE id = ?", id))
	if isNoRows(err) {
		return nil, model.ErrNotFound
	}
	return in, err
}

func (r *AIRepo) ListInsights(ctx context.Context, q ai.InsightQuery) ([]*ai.Insight, error) {
	var where []string
	var args []any
	if q.ProjectID != "" {
		where, args = append(where, "project_id = ?"), append(args, q.ProjectID)
	}
	if q.AssetID != "" {
		where, args = append(where, "asset_id = ?"), append(args, q.AssetID)
	}
	sqlStr := aiInsightSelect
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?"
	args = append(args, q.Limit, q.Offset)
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(rows *sql.Rows) (*ai.Insight, error) { return scanAIInsight(rows) })
}

func (r *AIRepo) FindCachedInsight(ctx context.Context, projectID, assetID, evidenceHash, provider, modelName, promptVersion string) (*ai.Insight, error) {
	return r.FindCachedInsightKind(ctx, projectID, assetID, ai.KindServiceInsight, evidenceHash, provider, modelName, promptVersion)
}

func (r *AIRepo) FindCachedInsightKind(ctx context.Context, projectID, assetID, kind, evidenceHash, provider, modelName, promptVersion string) (*ai.Insight, error) {
	in, err := scanAIInsight(r.db.QueryRowContext(ctx, aiInsightSelect+` WHERE project_id=?
 AND asset_id=? AND kind=? AND evidence_hash=? AND provider=? AND model=? AND prompt_version=?`,
		projectID, assetID, kind, evidenceHash, provider, modelName, promptVersion))
	if isNoRows(err) {
		return nil, nil
	}
	return in, err
}

// CompleteInsightRun commits the visible result and terminal Run together.
func (r *AIRepo) CompleteInsightRun(ctx context.Context, run *ai.Run, insight *ai.Insight) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertAIInsight(ctx, tx, insight); err != nil {
		return err
	}
	version := run.Version
	if err := updateAIRun(ctx, tx, run); err != nil {
		run.Version = version
		return err
	}
	if err := tx.Commit(); err != nil {
		run.Version = version
		return err
	}
	return nil
}

// CompleteJSRun persists the insight, immutable per-run candidate observations
// and terminal Run in one transaction. Any candidate error fails the whole run.
func (r *AIRepo) CompleteJSRun(ctx context.Context, run *ai.Run, insight *ai.Insight, endpoints []ai.JSEndpoint) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertAIInsight(ctx, tx, insight); err != nil {
		return 0, err
	}
	written, err := writeJSEndpointsTx(ctx, tx, run, endpoints)
	if err != nil {
		return 0, err
	}
	version := run.Version
	if err := updateAIRun(ctx, tx, run); err != nil {
		run.Version = version
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		run.Version = version
		return 0, err
	}
	return written, nil
}

func (r *AIRepo) CompleteCachedJSRun(ctx context.Context, run *ai.Run, endpoints []ai.JSEndpoint) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	written, err := writeJSEndpointsTx(ctx, tx, run, endpoints)
	if err != nil {
		return 0, err
	}
	version := run.Version
	if err := updateAIRun(ctx, tx, run); err != nil {
		run.Version = version
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		run.Version = version
		return 0, err
	}
	return written, nil
}

func (r *AIRepo) ReplayJSRun(ctx context.Context, run *ai.Run, endpoints []ai.JSEndpoint) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO ai_run (id, project_id, scan_id, asset_id, kind, mode, status, provider, model,
 prompt_version, action_round, summary, model_calls, input_tokens, output_tokens, cache_hit, error,
 user_id, token_usage_source, version, created_at, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.ProjectID, run.ScanID, run.AssetID, run.Kind, run.Mode, run.Status, run.Provider, run.Model,
		run.PromptVersion, run.ActionRound, run.Summary, run.ModelCalls, run.InputTokens, run.OutputTokens, run.CacheHit, run.Error,
		run.UserID, run.TokenUsageSource, run.Version, formatTime(run.CreatedAt), nullableTime(run.StartedAt), nullableTime(run.FinishedAt)); err != nil {
		return 0, err
	}
	written, err := writeJSEndpointsTx(ctx, tx, run, endpoints)
	if err != nil {
		return 0, err
	}
	return written, tx.Commit()
}

var _ ai.RunCompletionStore = (*AIRepo)(nil)
var _ ai.AssistStore = (*AIRepo)(nil)

const localChatOwner = "local"

// AppendChatMessage is the local/legacy embedding path. API calls use the
// explicit owner-aware methods below.
func (r *AIRepo) AppendChatMessage(ctx context.Context, m *ai.StoredChatMessage) error {
	if m.UserID == "" {
		m.UserID = localChatOwner
	}
	return r.AppendOwnedChatMessage(ctx, m)
}

func (r *AIRepo) AppendOwnedChatMessage(ctx context.Context, m *ai.StoredChatMessage) error {
	calls := m.ToolCalls
	if calls == nil {
		calls = []ai.ChatToolCall{}
	}
	raw, err := json.Marshal(calls)
	if err != nil {
		return err
	}
	if strings.TrimSpace(m.UserID) == "" {
		return fmt.Errorf("chat owner is required")
	}
	_, err = r.db.ExecContext(ctx, `
INSERT INTO ai_chat_message (id, conversation_id, user_id, project_id, role, content, tool_calls, is_error, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ConversationID, m.UserID, m.ProjectID, m.Role, m.Content, string(raw), m.Error, formatTime(m.CreatedAt))
	return err
}

const chatMessageSelect = `SELECT id, conversation_id, user_id, project_id, role, content, tool_calls, is_error, created_at FROM ai_chat_message`

func scanChatMessages(rows *sql.Rows) ([]*ai.StoredChatMessage, error) {
	defer func() { _ = rows.Close() }()
	out := make([]*ai.StoredChatMessage, 0)
	for rows.Next() {
		var m ai.StoredChatMessage
		var calls, created []byte
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.UserID, &m.ProjectID, &m.Role, &m.Content, &calls, &m.Error, &created); err != nil {
			return nil, err
		}
		if len(calls) > 0 {
			_ = json.Unmarshal(calls, &m.ToolCalls)
		}
		m.CreatedAt = parseTime(created)
		out = append(out, &m)
	}
	return out, rows.Err()
}

func (r *AIRepo) ListOwnedChatMessages(ctx context.Context, userID, projectID, conversationID string, limit int) ([]*ai.StoredChatMessage, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := r.db.QueryContext(ctx, chatMessageSelect+`
 WHERE user_id=? AND project_id=? AND conversation_id=? ORDER BY created_at ASC, id ASC LIMIT ?`, userID, projectID, conversationID, limit)
	if err != nil {
		return nil, err
	}
	return scanChatMessages(rows)
}

func (r *AIRepo) ListChatMessages(ctx context.Context, conversationID string, limit int) ([]*ai.StoredChatMessage, error) {
	return r.ListOwnedChatMessages(ctx, localChatOwner, "", conversationID, limit)
}

func (r *AIRepo) ClearOwnedChatMessages(ctx context.Context, userID, projectID, conversationID string) (int, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM ai_chat_message WHERE user_id=? AND project_id=? AND conversation_id=?`, userID, projectID, conversationID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (r *AIRepo) ClearChatMessages(ctx context.Context, conversationID string) (int, error) {
	return r.ClearOwnedChatMessages(ctx, localChatOwner, "", conversationID)
}

var _ ai.OwnedChatStore = (*AIRepo)(nil)
