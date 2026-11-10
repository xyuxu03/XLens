package einoadk_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/ai/einoadk"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/storage"
)

type approvalTools struct {
	action       *ai.Action
	proposeCalls int
	resolveCalls int
}

func (f *approvalTools) GetAsset(context.Context, string) (*asset.Asset, error) {
	return &asset.Asset{ID: "a1", ProjectID: "p1", Type: asset.TypeURL, Value: "https://example.test"}, nil
}

func (f *approvalTools) Propose(context.Context, ai.ActionProposal) (*ai.Action, error) {
	f.proposeCalls++
	cp := *f.action
	return &cp, nil
}

func (f *approvalTools) ResolveProposal(_ context.Context, actionID string, approved bool) (*ai.Action, error) {
	f.resolveCalls++
	f.action.Status = ai.ActionRejected
	if approved {
		f.action.Status = ai.ActionApproved
	}
	cp := *f.action
	return &cp, nil
}

func TestAssistCheckpointResumeAfterSQLiteReopen(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var requests []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		mu.Lock()
		requests = append(requests, request)
		call := len(requests)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if call == 1 {
			require.Contains(t, string(mustRawJSON(t, request["tools"])), "propose_capability")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "chatcmpl-propose", "object": "chat.completion", "created": 1, "model": "test-model",
				"choices": []map[string]any{{
					"index": 0, "finish_reason": "tool_calls",
					"message": map[string]any{"role": "assistant", "content": nil, "tool_calls": []map[string]any{{
						"id": "call-action-1", "type": "function", "function": map[string]any{
							"name":      "propose_capability",
							"arguments": `{"capability":"crawl","targets":["https://example.test"],"rate":"normal","reason":"coverage gap","evidence_refs":["asset:a1"]}`,
						},
					}}},
				}},
				"usage": map[string]any{"prompt_tokens": 20, "completion_tokens": 5, "total_tokens": 25},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-final", "object": "chat.completion", "created": 2, "model": "test-model",
			"choices": []map[string]any{{
				"index": 0, "finish_reason": "stop",
				"message": map[string]any{"role": "assistant", "content": "审批结果已记录。"},
			}},
			"usage": map[string]any{"prompt_tokens": 30, "completion_tokens": 6, "total_tokens": 36},
		})
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "checkpoint.db")
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	require.NoError(t, storage.NewProjectRepo(db).CreateProject(ctx, &asset.Project{ID: "p1", Name: "p1", CreatedAt: time.Now()}))
	now := time.Now().UTC()
	run := &ai.Run{
		ID: "air-checkpoint", ProjectID: "p1", AssetID: "a1", Kind: ai.KindReconPlanner, Mode: ai.ModeAssist,
		Status: ai.RunRunning, Provider: "openai", Model: "test-model", PromptVersion: ai.ReconPromptVersion,
		CreatedAt: now, StartedAt: &now,
	}
	require.NoError(t, storage.NewAIRepo(db).CreateRun(ctx, run))
	cfg := ai.Config{Provider: "openai", BaseURL: server.URL, Model: "test-model", APIKey: "test-key", TimeoutSeconds: 30, MaxOutputTokens: 128}
	newRequest := func(repo *storage.AIRepo, tools *approvalTools) ai.AssistAgentRequest {
		return ai.AssistAgentRequest{RunID: run.ID, Config: cfg, Tools: tools, Checkpoint: repo, RemainingCalls: 4, RemainingTokens: 1000}
	}
	firstTools := &approvalTools{action: &ai.Action{ID: "aia-1", RunID: run.ID, ProjectID: "p1", Round: 1, Capability: "crawl", Status: ai.ActionProposed}}
	firstAgent, err := einoadk.NewAssistAgent(ctx, newRequest(storage.NewAIRepo(db), firstTools))
	require.NoError(t, err)
	firstTurn, err := firstAgent.Run(ctx, "Investigate the existing asset")
	require.NoError(t, err)
	require.Equal(t, "aia-1", firstTurn.PendingActionID)
	require.NotEmpty(t, firstTurn.InterruptID)
	require.Equal(t, 1, firstTurn.ModelCalls)
	require.Equal(t, 20, firstTurn.InputTokens)
	require.Equal(t, 1, firstTools.proposeCalls)
	_, ok, err := storage.NewAIRepo(db).Get(ctx, run.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, db.Close())

	// Reopen SQLite and construct a new model, Agent, Runner and tool closure.
	// Only the durable checkpoint and interrupt ID cross this boundary.
	db, err = storage.Connect(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	repo := storage.NewAIRepo(db)
	secondTools := &approvalTools{action: &ai.Action{ID: "aia-1", RunID: run.ID, ProjectID: "p1", Round: 1, Capability: "crawl", Status: ai.ActionProposed}}
	secondAgent, err := einoadk.NewAssistAgent(ctx, newRequest(repo, secondTools))
	require.NoError(t, err)
	secondTurn, err := secondAgent.Resume(ctx, firstTurn.InterruptID, true)
	require.NoError(t, err)
	require.Equal(t, "审批结果已记录。", secondTurn.Output)
	require.Empty(t, secondTurn.PendingActionID)
	require.Equal(t, 1, secondTurn.ModelCalls)
	require.Equal(t, 1, secondTools.resolveCalls)
	require.Zero(t, secondTools.proposeCalls)

	mu.Lock()
	require.Len(t, requests, 2)
	secondRequest := mustRawJSON(t, requests[1])
	mu.Unlock()
	require.Contains(t, string(secondRequest), `"role":"tool"`)
	require.Contains(t, string(secondRequest), `"tool_call_id":"call-action-1"`)
	require.Contains(t, string(secondRequest), "aia-1")
	require.Contains(t, string(secondRequest), "approved")
	require.NoError(t, repo.Delete(ctx, run.ID))
}

func mustRawJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}
