package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// AIRepo persists optional AI runs and insights without widening the scanner
// store contract. It can be injected directly at the runtime boundary.
type AIRepo struct{ db *sql.DB }

func NewAIRepo(db *sql.DB) *AIRepo { return &AIRepo{db: db} }

func (r *AIRepo) CreateRun(ctx context.Context, run *ai.Run) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO ai_run (id, project_id, scan_id, asset_id, kind, mode, status, provider, model,
 prompt_version, action_round, summary, model_calls, input_tokens, output_tokens, cache_hit, error,
 created_at, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.ProjectID, run.ScanID, run.AssetID, run.Kind, run.Mode, run.Status, run.Provider, run.Model,
		run.PromptVersion, run.ActionRound, run.Summary, run.ModelCalls, run.InputTokens, run.OutputTokens, run.CacheHit, run.Error,
		formatTime(run.CreatedAt), nullableTime(run.StartedAt), nullableTime(run.FinishedAt))
	return err
}

const aiRunSelect = `SELECT id, project_id, scan_id, asset_id, kind, mode, status, provider, model,
 prompt_version, action_round, summary, model_calls, input_tokens, output_tokens, cache_hit, error,
 created_at, started_at, finished_at FROM ai_run`

func scanAIRun(row interface{ Scan(...any) error }) (*ai.Run, error) {
	var run ai.Run
	var started, finished sql.NullString
	var created []byte
	if err := row.Scan(&run.ID, &run.ProjectID, &run.ScanID, &run.AssetID, &run.Kind, &run.Mode, &run.Status,
		&run.Provider, &run.Model, &run.PromptVersion, &run.ActionRound, &run.Summary, &run.ModelCalls, &run.InputTokens,
		&run.OutputTokens, &run.CacheHit, &run.Error, &created, &started, &finished); err != nil {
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

func (r *AIRepo) UpdateRun(ctx context.Context, run *ai.Run) error {
	_, err := r.db.ExecContext(ctx, `UPDATE ai_run SET status=?, action_round=?, summary=?, model_calls=?, input_tokens=?,
 output_tokens=?, cache_hit=?, error=?, started_at=?, finished_at=? WHERE id=?`,
		run.Status, run.ActionRound, run.Summary, run.ModelCalls, run.InputTokens, run.OutputTokens, run.CacheHit, run.Error,
		nullableTime(run.StartedAt), nullableTime(run.FinishedAt), run.ID)
	return err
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

func (r *AIRepo) CreateInsight(ctx context.Context, in *ai.Insight) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO ai_insight (id, run_id, project_id, asset_id, kind, summary, labels,
 confidence, verification, evidence_refs, payload, provider, model, prompt_version,
 evidence_hash, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.ID, in.RunID, in.ProjectID, in.AssetID, in.Kind, in.Summary, mustJSON(in.Labels),
		in.Confidence, in.Verification, mustJSON(in.EvidenceRefs), rawJSON(in.Payload),
		in.Provider, in.Model, in.PromptVersion, in.EvidenceHash, formatTime(in.CreatedAt))
	return err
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

var _ ai.AssistStore = (*AIRepo)(nil)

// AppendChatMessage persists one chat turn.
func (r *AIRepo) AppendChatMessage(ctx context.Context, m *ai.StoredChatMessage) error {
	calls := m.ToolCalls
	if calls == nil {
		calls = []ai.ChatToolCall{}
	}
	raw, err := json.Marshal(calls)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
INSERT INTO ai_chat_message (id, conversation_id, role, content, tool_calls, is_error, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ConversationID, m.Role, m.Content, string(raw), m.Error, formatTime(m.CreatedAt))
	return err
}

const chatMessageSelect = `SELECT id, conversation_id, role, content, tool_calls, is_error, created_at FROM ai_chat_message`

// ListChatMessages returns one conversation's transcript, oldest first.
func (r *AIRepo) ListChatMessages(ctx context.Context, conversationID string, limit int) ([]*ai.StoredChatMessage, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := r.db.QueryContext(ctx,
		chatMessageSelect+` WHERE conversation_id = ? ORDER BY created_at ASC, id ASC LIMIT ?`, conversationID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]*ai.StoredChatMessage, 0)
	for rows.Next() {
		var m ai.StoredChatMessage
		var calls, created []byte
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &calls, &m.Error, &created); err != nil {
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

// ClearChatMessages deletes a conversation's transcript and reports how many
// rows were removed.
func (r *AIRepo) ClearChatMessages(ctx context.Context, conversationID string) (int, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM ai_chat_message WHERE conversation_id = ?`, conversationID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
