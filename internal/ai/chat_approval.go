package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const chatToolCapability = "chat_tool"

type chatToolEnvelope struct {
	ProjectID string          `json:"project_id"`
	Args      json.RawMessage `json:"args"`
}

func isChatWriteTool(name string) bool {
	switch strings.TrimSpace(name) {
	case "recon_start", "create_project", "create_schedule", "run_schedule", "set_schedule_enabled":
		return true
	default:
		return false
	}
}

func (s *Service) proposeChatAction(ctx context.Context, run *Run, projectID, toolName string, args json.RawMessage) (*Action, error) {
	store, ok := s.store.(AssistStore)
	if !ok {
		return nil, fmt.Errorf("%w: approval store is not configured", ErrDisabled)
	}
	if !isChatWriteTool(toolName) {
		return nil, fmt.Errorf("%w: not a chat write tool", ErrInvalidInput)
	}
	if len(args) == 0 || !json.Valid(args) {
		return nil, fmt.Errorf("%w: tool args must be a JSON object", ErrInvalidInput)
	}
	envelope, err := json.Marshal(chatToolEnvelope{ProjectID: projectID, Args: args})
	if err != nil {
		return nil, err
	}
	preview, err := json.Marshal(struct {
		ProjectID string          `json:"project_id"`
		Tool      string          `json:"tool"`
		Args      json.RawMessage `json:"args"`
	}{ProjectID: projectID, Tool: toolName, Args: RedactJSON(args)})
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(append([]byte(run.ID+"\x00"+projectID+"\x00"+toolName+"\x00"), args...))
	action := &Action{
		ID: "aia_" + uuid.NewString(), RunID: run.ID, ProjectID: run.ProjectID, Round: 1,
		Capability: chatToolCapability, Targets: []string{}, Reason: "Chat 写操作需要人工审批",
		Status: ActionProposed, DedupeKey: hex.EncodeToString(hash[:]), CreatedAt: s.now().UTC(),
		UserID: principalFrom(ctx).UserID, ToolName: toolName, ToolArgs: envelope, Preview: preview,
	}
	if err := store.CreateAction(ctx, action); err != nil {
		return nil, err
	}
	return action, nil
}

func (s *Service) decideChatAction(ctx context.Context, store AssistStore, action *Action, run *Run, approved bool) (*AssistRunResult, error) {
	if run.Kind != ChatKind || run.Status != RunWaitingApproval || action.ToolName == "" {
		return nil, fmt.Errorf("%w: chat run is not waiting for this action", ErrActionConflict)
	}
	if principalFrom(ctx).Role == "viewer" {
		return nil, fmt.Errorf("%w: viewer cannot approve writes", ErrActionConflict)
	}
	if claimer, ok := store.(interface {
		ClaimAction(context.Context, *Action) error
	}); ok {
		if err := claimer.ClaimAction(ctx, action); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrActionConflict, err)
		}
	}
	now := s.now().UTC()
	action.DecidedAt = &now
	if !approved {
		action.Status = ActionRejected
		action.FinishedAt = &now
		if err := store.UpdateAction(ctx, action); err != nil {
			return nil, err
		}
		run.Status = RunCompleted
		run.Summary = "已拒绝 Chat 写操作；未执行任何外部副作用。"
		run.FinishedAt = &now
		if err := store.UpdateRun(ctx, run); err != nil {
			return nil, err
		}
		return s.assistResult(run.ID)
	}

	var envelope chatToolEnvelope
	if err := json.Unmarshal(action.ToolArgs, &envelope); err != nil || len(envelope.Args) == 0 {
		return nil, fmt.Errorf("%w: invalid persisted chat tool arguments", ErrInvalidAction)
	}
	action.Status = ActionRunning
	if err := store.UpdateAction(ctx, action); err != nil {
		return nil, err
	}
	run.Status = RunWaitingAction
	run.FinishedAt = nil
	if err := store.UpdateRun(ctx, run); err != nil {
		return nil, err
	}
	result, execErr := s.chatExec.Execute(ctx, envelope.ProjectID, action.ToolName, envelope.Args)
	result = RedactToolResult(result)
	if len(result) > maxChatResultLength {
		result = result[:maxChatResultLength] + "…[truncated]"
	}
	now = s.now().UTC()
	action.FinishedAt = &now
	if execErr != nil {
		action.Status = ActionFailed
		action.Error = RedactText(execErr.Error())
		if err := store.UpdateAction(context.Background(), action); err != nil {
			return nil, err
		}
		return nil, s.failRun(run, execErr)
	}
	action.Status = ActionDone
	summary, err := json.Marshal(map[string]any{"tool": action.ToolName, "result": result})
	if err != nil {
		return nil, err
	}
	action.ResultSummary = summary
	if err := store.UpdateAction(context.Background(), action); err != nil {
		return nil, err
	}
	run.Status = RunCompleted
	run.Summary = fmt.Sprintf("Chat 写操作 %s 已批准并执行。", action.ToolName)
	run.Error = ""
	run.FinishedAt = &now
	if err := store.UpdateRun(context.Background(), run); err != nil {
		return nil, err
	}
	return s.assistResult(run.ID)
}
