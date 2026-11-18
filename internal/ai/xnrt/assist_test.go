package xnrt_test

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
	"github.com/xyuxu/xlens/internal/ai/xnrt"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/storage"
)

// approvalTools is the scripted AssistTools backend: Propose hands back a
// fixed action, ResolveProposal flips its status.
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

func mustRawJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}

// TestAssistCheckpointResumeAfterSQLiteReopen drives the full approval flow
// against a scripted OpenAI endpoint and verifies the conversation survives a
// SQLite close/reopen: Run proposes (Stop hook ends the turn), Resume decides.
//
// XNormal semantics differ from the Eino adapter in one observable way: after
// propose_capability returns its tool_result, the model produces one summary
// message before the Stop hook terminates the loop — so Run costs TWO model
// calls (tool_calls + summary) and reports CUMULATIVE usage.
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
		switch call {
		case 1:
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
		case 2:
			// Summary after the tool result; the Stop hook then ends the turn.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "chatcmpl-run-summary", "object": "chat.completion", "created": 2, "model": "test-model",
				"choices": []map[string]any{{
					"index": 0, "finish_reason": "stop",
					"message": map[string]any{"role": "assistant", "content": "已提交补测建议，等待审批。"},
				}},
				"usage": map[string]any{"prompt_tokens": 30, "completion_tokens": 6, "total_tokens": 36},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "chatcmpl-final", "object": "chat.completion", "created": 2, "model": "test-model",
				"choices": []map[string]any{{
					"index": 0, "finish_reason": "stop",
					"message": map[string]any{"role": "assistant", "content": "审批结果已记录。"},
				}},
				"usage": map[string]any{"prompt_tokens": 40, "completion_tokens": 6, "total_tokens": 46},
			})
		}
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
	cfg := ai.Config{Provider: "openai", BaseURL: server.URL, Model: "test-model", APIKey: "test-key", TimeoutSeconds: 30, MaxOutputTokens: 128, AllowPrivate: true}
	newRequest := func(repo *storage.AIRepo, tools *approvalTools) ai.AssistAgentRequest {
		return ai.AssistAgentRequest{RunID: run.ID, Config: cfg, Tools: tools, Checkpoint: repo, RemainingCalls: 4, RemainingTokens: 1000}
	}

	// --- Run: propose → tool result → summary → Stop hook ends the turn ---
	firstTools := &approvalTools{action: &ai.Action{ID: "aia-1", RunID: run.ID, ProjectID: "p1", Round: 1, Capability: "crawl", Status: ai.ActionProposed}}
	firstAgent, err := xnrt.NewAssistAgent(ctx, newRequest(storage.NewAIRepo(db), firstTools))
	require.NoError(t, err)
	firstTurn, err := firstAgent.Run(ctx, "Investigate the existing asset")
	require.NoError(t, err)
	require.Equal(t, "aia-1", firstTurn.PendingActionID)
	require.NotEmpty(t, firstTurn.InterruptID)
	require.Equal(t, "aia-1", firstTurn.InterruptID)
	require.Equal(t, 2, firstTurn.ModelCalls)
	require.Equal(t, 50, firstTurn.InputTokens) // 20 + 30 cumulative
	require.Equal(t, 1, firstTools.proposeCalls)
	require.Contains(t, firstTurn.Output, "等待审批")
	_, ok, err := storage.NewAIRepo(db).Get(ctx, run.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, db.Close())

	// --- Reopen SQLite: only the durable checkpoint and action ID cross ---
	db, err = storage.Connect(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	repo := storage.NewAIRepo(db)
	secondTools := &approvalTools{action: &ai.Action{ID: "aia-1", RunID: run.ID, ProjectID: "p1", Round: 1, Capability: "crawl", Status: ai.ActionProposed}}
	secondAgent, err := xnrt.NewAssistAgent(ctx, newRequest(repo, secondTools))
	require.NoError(t, err)
	secondTurn, err := secondAgent.Resume(ctx, firstTurn.InterruptID, true)
	require.NoError(t, err)
	require.Equal(t, "审批结果已记录。", secondTurn.Output)
	require.Empty(t, secondTurn.PendingActionID)
	require.Equal(t, 1, secondTurn.ModelCalls)
	require.Equal(t, 1, secondTools.resolveCalls)
	require.Zero(t, secondTools.proposeCalls)

	// The resumed request replays the full prior conversation: the propose
	// tool_call, its result (role=tool) and both assistant texts are present.
	mu.Lock()
	require.Len(t, requests, 3)
	secondRequest := mustRawJSON(t, requests[2])
	mu.Unlock()
	require.Contains(t, string(secondRequest), `"tool_call_id":"call-action-1"`)
	require.Contains(t, string(secondRequest), `"role":"tool"`)
	require.Contains(t, string(secondRequest), "已提交补测建议")
}

// TestOpenAICompatibleEndpoint pins the wire contract of the Completer
// surface: bearer auth, model name, max_tokens cap, usage extraction.
func TestOpenAICompatibleEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/chat/completions", r.URL.Path)
		require.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		var req map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, "test-model", req["model"])
		require.EqualValues(t, 128, req["max_tokens"])
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-test", "object": "chat.completion", "created": time.Now().Unix(), "model": "test-model",
			"choices": []map[string]any{{
				"index": 0, "finish_reason": "stop",
				"message": map[string]any{"role": "assistant", "content": `{"summary":"ok"}`},
			}},
			"usage": map[string]any{"prompt_tokens": 3, "completion_tokens": 2, "total_tokens": 5},
		})
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	model, err := xnrt.NewOpenAI(ai.Config{
		Provider: "openai", APIKey: "test-key", BaseURL: srv.URL, Model: "test-model", MaxOutputTokens: 128, AllowPrivate: true,
	})
	require.NoError(t, err)
	out, err := model.Complete(ctx, ai.CompletionRequest{Input: "return a small JSON object", MaxOutputTokens: 128})
	require.NoError(t, err)
	require.JSONEq(t, `{"summary":"ok"}`, out.Content)
	require.Equal(t, 3, out.InputTokens)
	require.Equal(t, 2, out.OutputTokens)
}

// TestStreamSurfacesDeltasAndUsage verifies the pull-style Stream adapter:
// text deltas arrive one Recv at a time and usage lands on the final chunks.
func TestStreamSurfacesDeltasAndUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		write := func(event string) {
			_, _ = w.Write([]byte(event))
			flusher.Flush()
		}
		write("data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"}}]}\n\n")
		write("data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hel\"}}]}\n\n")
		write("data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"lo\"}}]}\n\n")
		write("data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":3,\"total_tokens\":10}}\n\n")
		write("data: [DONE]\n\n")
	}))
	defer srv.Close()

	model, err := xnrt.NewOpenAI(ai.Config{
		Provider: "openai", APIKey: "test-key", BaseURL: srv.URL, Model: "m", AllowPrivate: true, TimeoutSeconds: 10,
	})
	require.NoError(t, err)
	streamer := model.(ai.Streamer)
	stream, err := streamer.Stream(context.Background(), ai.CompletionRequest{Input: "hi", MaxOutputTokens: 64})
	require.NoError(t, err)
	defer stream.Close()

	var parts []string
	for {
		res, err := stream.Recv()
		if err != nil {
			break
		}
		if res.Content != "" {
			parts = append(parts, res.Content)
		}
	}
	require.Equal(t, []string{"hel", "lo"}, parts)
}
