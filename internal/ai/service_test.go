package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type fakeCompleter struct {
	calls  int
	result ai.CompletionResult
	err    error
}

func (f *fakeCompleter) Complete(context.Context, ai.CompletionRequest) (ai.CompletionResult, error) {
	f.calls++
	return f.result, f.err
}

func validModelResponse(assetID string) string {
	return `{"summary":"该服务表现为 SSH 远程管理服务。","labels":["ssh","remote-admin"],"confidence":"high","service_name":"OpenSSH","technologies":["OpenSSH"],"purpose":"remote-admin","priority":"normal","rationale":"Banner 明确包含 SSH 协议与 OpenSSH 标识。","evidence_refs":["asset:` + assetID + `"]}`
}

func newTestService(t *testing.T, model ai.Completer) (*ai.Service, *storage.Store, *storage.Store, *asset.Asset) {
	t.Helper()
	ctx := context.Background()
	// One store for both assets and AI runs: the run row carries a foreign key
	// to project, so a second, project-less database would (correctly) reject it.
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "ai-test", CreatedAt: time.Now()}))
	a := &asset.Asset{
		ID: "a1", ProjectID: "p1", Type: asset.TypeService, Value: "192.0.2.1/22/ssh",
		Attrs:  map[string]any{"banner": "SSH-2.0-OpenSSH_9.6", "version": "OpenSSH_9.6"},
		Source: "fingerprintx", SourceScanID: "scan-1", FirstSeen: time.Now(), LastSeen: time.Now(),
	}
	require.NoError(t, store.UpsertAsset(ctx, a))
	svc := ai.NewService(store, store, store, func(ai.Config) (ai.Completer, error) { return model, nil })
	_, err := svc.UpdateConfig(ctx, ai.Config{
		Enabled: true, Provider: "openai", BaseURL: "http://127.0.0.1:11434/v1",
		Model: "test-model", APIKey: "secret", TimeoutSeconds: 30, MaxOutputTokens: 1024,
	})
	require.NoError(t, err)
	return svc, store, store, a
}

func TestServiceInsightAndEvidenceCache(t *testing.T) {
	model := &fakeCompleter{}
	svc, _, _, a := newTestService(t, model)
	model.result = ai.CompletionResult{Content: validModelResponse(a.ID), InputTokens: 100, OutputTokens: 40}
	ctx := context.Background()

	first, err := svc.AnalyzeAsset(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, ai.RunCompleted, first.Run.Status)
	require.False(t, first.Run.CacheHit)
	require.Equal(t, 1, first.Run.ModelCalls)
	require.Equal(t, 100, first.Run.InputTokens)
	require.Equal(t, 40, first.Run.OutputTokens)
	require.Equal(t, ai.VerificationInferred, first.Insight.Verification)
	require.Equal(t, "OpenSSH", mustPayload(t, first.Insight.Payload)["service_name"])

	second, err := svc.AnalyzeAsset(ctx, a.ID)
	require.NoError(t, err)
	require.True(t, second.Run.CacheHit)
	require.Zero(t, second.Run.ModelCalls)
	require.Equal(t, first.Insight.ID, second.Insight.ID)
	require.NotEqual(t, first.Run.ID, second.Run.ID)
	require.Equal(t, 1, model.calls)

	cfg, err := svc.Config(ctx)
	require.NoError(t, err)
	require.True(t, cfg.APIKeySet)
}

func TestInvalidModelResponseFailsRunWithoutInsight(t *testing.T) {
	model := &fakeCompleter{result: ai.CompletionResult{Content: `{"summary":"invented"}`}}
	svc, _, store, a := newTestService(t, model)

	_, err := svc.AnalyzeAsset(context.Background(), a.ID)
	require.Error(t, err)
	require.Equal(t, 1, model.calls)
	runs, err := store.ListRuns(context.Background(), ai.RunQuery{AssetID: a.ID, Limit: 10})
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.Equal(t, ai.RunFailed, runs[0].Status)
	require.NotEmpty(t, runs[0].Error)
	insights, err := store.ListInsights(context.Background(), ai.InsightQuery{AssetID: a.ID, Limit: 10})
	require.NoError(t, err)
	require.Empty(t, insights)
}

func TestDisabledAIDoesNotCallModel(t *testing.T) {
	model := &fakeCompleter{}
	svc, _, _, a := newTestService(t, model)
	_, err := svc.UpdateConfig(context.Background(), ai.Config{
		Enabled: false, Provider: "openai", BaseURL: "http://127.0.0.1:11434/v1",
		Model: "test-model", TimeoutSeconds: 30, MaxOutputTokens: 1024,
	})
	require.NoError(t, err)
	_, err = svc.AnalyzeAsset(context.Background(), a.ID)
	require.ErrorIs(t, err, ai.ErrDisabled)
	require.Zero(t, model.calls)
}

func TestModelFailureIsPersisted(t *testing.T) {
	model := &fakeCompleter{err: errors.New("provider unavailable")}
	svc, _, store, a := newTestService(t, model)
	_, err := svc.AnalyzeAsset(context.Background(), a.ID)
	require.ErrorContains(t, err, "provider unavailable")
	run, err := store.ListRuns(context.Background(), ai.RunQuery{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, ai.RunFailed, run[0].Status)
}

func mustPayload(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}
