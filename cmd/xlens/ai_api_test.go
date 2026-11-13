package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	xlai "github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type apiFakeModel struct{ content string }

func (m *apiFakeModel) Complete(context.Context, xlai.CompletionRequest) (xlai.CompletionResult, error) {
	return xlai.CompletionResult{Content: m.content, InputTokens: 10, OutputTokens: 5}, nil
}

type apiAssistFactory struct {
	runs     atomic.Int32
	actionID atomic.Value
}

func (f *apiAssistFactory) New(_ context.Context, req xlai.AssistAgentRequest) (xlai.AssistAgent, error) {
	return &apiAssistAgent{factory: f, tools: req.Tools}, nil
}

type apiAssistAgent struct {
	factory *apiAssistFactory
	tools   xlai.AssistTools
}

func (a *apiAssistAgent) Run(ctx context.Context, _ string) (xlai.AssistTurn, error) {
	turn := xlai.AssistTurn{ModelCalls: 1, InputTokens: 10, OutputTokens: 5}
	if a.factory.runs.Add(1) > 1 {
		turn.Output = "no further coverage gap"
		return turn, nil
	}
	action, err := a.tools.Propose(ctx, xlai.ActionProposal{
		Capability: "crawl", Targets: []string{"https://example.test"}, Reason: "coverage gap", EvidenceRefs: []string{"asset:a1"},
	})
	if err != nil {
		return turn, err
	}
	turn.PendingActionID, turn.InterruptID = action.ID, "api-interrupt"
	a.factory.actionID.Store(action.ID)
	return turn, nil
}

func (a *apiAssistAgent) Resume(ctx context.Context, _ string, approved bool) (xlai.AssistTurn, error) {
	actionID, _ := a.factory.actionID.Load().(string)
	if _, err := a.tools.ResolveProposal(ctx, actionID, approved); err != nil {
		return xlai.AssistTurn{}, err
	}
	return xlai.AssistTurn{ModelCalls: 1, InputTokens: 10, OutputTokens: 5, Output: "approval recorded"}, nil
}

type apiReconRunner struct{}

func (apiReconRunner) Validate(context.Context, *xlai.Action) error { return nil }
func (apiReconRunner) Start(context.Context, *xlai.Action) (string, error) {
	return "scan-api-assist", nil
}
func (apiReconRunner) Wait(_ context.Context, action *xlai.Action) (*xlai.ActionResult, error) {
	return &xlai.ActionResult{ScanID: action.ReconRunID, Status: "completed", AssetCounts: map[string]int{}, Assets: []xlai.ActionAsset{}}, nil
}
func (apiReconRunner) Cancel(context.Context, string) error { return nil }

func TestAIConfigAndServiceInsightAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	// One database: ai_run.project_id is a foreign key to project.
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "api-ai", CreatedAt: time.Now()}))
	a := &asset.Asset{ID: "a1", ProjectID: "p1", Type: asset.TypeService, Value: "192.0.2.1/22/ssh", Attrs: map[string]any{"banner": "SSH-2.0-OpenSSH_9.6"}, FirstSeen: time.Now(), LastSeen: time.Now()}
	require.NoError(t, store.UpsertAsset(ctx, a))
	model := &apiFakeModel{content: `{"summary":"OpenSSH 管理服务","labels":["ssh"],"confidence":"high","service_name":"OpenSSH","technologies":["OpenSSH"],"purpose":"remote-admin","priority":"normal","rationale":"banner","evidence_refs":["asset:a1"]}`}
	assistFactory := &apiAssistFactory{}
	aiSvc := xlai.NewService(store, store, store, func(xlai.Config) (xlai.Completer, error) { return model, nil }).
		WithAssist(apiReconRunner{}, assistFactory.New, store)
	router := api.New(&service.Services{}, nil, "test-token").WithAI(aiSvc)
	engine := gin.New()
	router.Mount(engine)

	do := func(method, path string, body any) (int, any) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer test-token")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		var out any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return w.Code, out
	}

	code, cfgValue := do("PUT", "/api/v1/ai/config", map[string]any{
		"enabled": true, "provider": "openai", "base_url": "http://127.0.0.1:11434/v1",
		"model": "test-model", "api_key": "secret", "timeout_seconds": 30, "max_output_tokens": 1024,
	})
	cfg := cfgValue.(map[string]any)
	require.Equal(t, http.StatusOK, code, cfg)
	require.Equal(t, true, cfg["api_key_set"])
	require.NotContains(t, cfg, "api_key")

	code, resultValue := do("POST", "/api/v1/ai/runs", map[string]any{"asset_id": "a1"})
	result := resultValue.(map[string]any)
	require.Equal(t, http.StatusOK, code, result)
	run := result["run"].(map[string]any)
	require.Equal(t, "completed", run["status"])
	insight := result["insight"].(map[string]any)
	require.Equal(t, "inferred", insight["verification"])

	code, runs := do("GET", "/api/v1/ai/runs?asset_id=a1", nil)
	require.Equal(t, http.StatusOK, code)
	require.Len(t, runs, 1)
	code, insights := do("GET", "/api/v1/ai/insights?asset_id=a1", nil)
	require.Equal(t, http.StatusOK, code)
	require.Len(t, insights, 1)

	code, assistValue := do("POST", "/api/v1/ai/assist/runs", map[string]any{"asset_id": "a1"})
	require.Equal(t, http.StatusOK, code, assistValue)
	assist := assistValue.(map[string]any)
	assistRun := assist["run"].(map[string]any)
	require.Equal(t, "waiting_approval", assistRun["status"])
	actions := assist["actions"].([]any)
	require.Len(t, actions, 1)
	actionID := actions[0].(map[string]any)["id"].(string)

	code, approvedValue := do("POST", "/api/v1/ai/actions/"+actionID+"/approve", nil)
	require.Equal(t, http.StatusOK, code, approvedValue)
	approved := approvedValue.(map[string]any)
	require.Equal(t, "waiting_action", approved["run"].(map[string]any)["status"])
	code, _ = do("POST", "/api/v1/ai/actions/"+actionID+"/approve", nil)
	require.Equal(t, http.StatusConflict, code)
	require.Eventually(t, func() bool {
		run, err := store.GetRun(context.Background(), assistRun["id"].(string))
		return err == nil && run.Status == xlai.RunCompleted
	}, 3*time.Second, 10*time.Millisecond)
	code, actionList := do("GET", "/api/v1/ai/actions?run_id="+assistRun["id"].(string), nil)
	require.Equal(t, http.StatusOK, code)
	require.Len(t, actionList, 1)
}
