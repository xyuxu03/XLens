package ai_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type fakeJSSink struct {
	calls int
	got   []ai.JSEndpoint
	err   error
}

func (f *fakeJSSink) WriteJSEndpoints(_ context.Context, _, _ string, eps []ai.JSEndpoint) (int, error) {
	f.calls++
	f.got = append(f.got, eps...)
	if f.err != nil {
		return 0, f.err
	}
	return len(eps), nil
}

func newJSTestService(t *testing.T, model ai.Completer) (*ai.Service, *fakeJSSink) {
	t.Helper()
	ctx := context.Background()
	// One database for assets and AI runs (run.project_id is a foreign key).
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "js-test", CreatedAt: time.Now()}))
	sink := &fakeJSSink{}
	svc := ai.NewService(store, store, store, func(ai.Config) (ai.Completer, error) { return model, nil }).
		WithJSEndpointSink(sink)
	_, err := svc.UpdateConfig(ctx, ai.Config{
		Enabled: true, Provider: "openai", BaseURL: "http://127.0.0.1:11434/v1",
		Model: "test-model", APIKey: "k", TimeoutSeconds: 30, MaxOutputTokens: 1024,
	})
	require.NoError(t, err)
	return svc, sink
}

func jsSources() []ai.JSSource {
	return []ai.JSSource{{URL: "https://app.example.com/main.js", Content: "fetch('/api/v1/orders')"}}
}

func TestJSAnalyzeWritesEndpoints(t *testing.T) {
	model := &fakeCompleter{result: ai.CompletionResult{Content: `{"endpoints":[
	  {"method":"post","url":"/api/v1/orders","params":[{"name":"userId","in":"body","type":"int"},{"name":"page","in":"query","type":"int"}],"auth_required":true,"confidence":"candidate","evidence_refs":["js:https://app.example.com/main.js"],"from":"https://app.example.com/main.js"},
	  {"method":"GET","url":"https://app.example.com/api/v1/items","confidence":"weak","evidence_refs":["js:https://app.example.com/main.js"]}
	]}`, InputTokens: 120, OutputTokens: 60}}
	svc, sink := newJSTestService(t, model)

	res, err := svc.AnalyzeJSEndpoints(context.Background(), ai.JSAPIAnalyzeRequest{
		ProjectID: "p1", BaseOrigin: "https://app.example.com", Sources: jsSources(),
	})
	require.NoError(t, err)
	require.Equal(t, ai.RunCompleted, res.Run.Status)
	require.Equal(t, 1, res.Run.ModelCalls)
	require.Equal(t, 120, res.Run.InputTokens)
	require.Len(t, res.Endpoints, 2)
	require.Equal(t, ai.KindJSAPICandidates, res.Insight.Kind)
	require.Equal(t, 1, sink.calls)
	require.Equal(t, 2, res.Written)

	first := res.Endpoints[0]
	require.Equal(t, "POST", first.Method)
	require.Equal(t, "https://app.example.com/api/v1/orders", first.URL)
	require.True(t, first.AuthRequired)
	require.Len(t, first.Params, 2)
	require.Equal(t, "userId", first.Params[0].Name)
	require.Equal(t, "body", first.Params[0].In)

	second := res.Endpoints[1]
	require.Equal(t, "weak", second.Confidence)
	require.Equal(t, "https://app.example.com/main.js", second.From)
}

func TestJSAnalyzeDropsCrossOriginAndDanglingEvidence(t *testing.T) {
	model := &fakeCompleter{result: ai.CompletionResult{Content: `{"endpoints":[
	  {"url":"https://evil.example.net/api/x","evidence_refs":["js:https://app.example.com/main.js"]},
	  {"url":"/api/ok","evidence_refs":["js:https://nope.js"]}
	]}`}}
	svc, sink := newJSTestService(t, model)

	res, err := svc.AnalyzeJSEndpoints(context.Background(), ai.JSAPIAnalyzeRequest{
		ProjectID: "p1", BaseOrigin: "https://app.example.com", Sources: jsSources(),
	})
	require.NoError(t, err)
	require.Empty(t, res.Endpoints)
	require.Equal(t, 0, res.Written)
	require.Equal(t, 0, sink.calls) // nothing valid -> sink is not invoked
}

func TestJSAnalyzeInvalidMethodIsDropped(t *testing.T) {
	model := &fakeCompleter{result: ai.CompletionResult{Content: `{"endpoints":[
	  {"method":"TRACE","url":"/x","evidence_refs":["js:https://app.example.com/main.js"]}
	]}`}}
	svc, _ := newJSTestService(t, model)
	res, err := svc.AnalyzeJSEndpoints(context.Background(), ai.JSAPIAnalyzeRequest{
		ProjectID: "p1", BaseOrigin: "https://app.example.com", Sources: jsSources(),
	})
	require.NoError(t, err)
	require.Empty(t, res.Endpoints)
}

func TestJSAnalyzeEvidenceCacheSkipsModel(t *testing.T) {
	model := &fakeCompleter{result: ai.CompletionResult{Content: `{"endpoints":[]}`}}
	svc, _ := newJSTestService(t, model)
	ctx := context.Background()
	req := ai.JSAPIAnalyzeRequest{ProjectID: "p1", BaseOrigin: "https://app.example.com", Sources: jsSources()}

	first, err := svc.AnalyzeJSEndpoints(ctx, req)
	require.NoError(t, err)
	require.False(t, first.Run.CacheHit)
	require.Equal(t, 1, model.calls)

	second, err := svc.AnalyzeJSEndpoints(ctx, req)
	require.NoError(t, err)
	require.True(t, second.Run.CacheHit)
	require.Zero(t, second.Run.ModelCalls)
	require.Equal(t, first.Insight.ID, second.Insight.ID)
	require.Equal(t, 1, model.calls)
}

func TestJSAnalyzeCandidateErrorFailsRun(t *testing.T) {
	model := &fakeCompleter{result: ai.CompletionResult{Content: `{"endpoints":[{"method":"GET","url":"/api","confidence":"candidate","evidence_refs":["js:https://app.example.com/main.js"]}]}`}}
	svc, store, _, _ := newTestService(t, model)
	sink := &fakeJSSink{err: errors.New("candidate write denied")}
	svc.WithJSEndpointSink(sink)
	_, err := svc.AnalyzeJSEndpoints(context.Background(), ai.JSAPIAnalyzeRequest{
		ProjectID: "p1", BaseOrigin: "https://app.example.com", Sources: jsSources(),
	})
	require.ErrorContains(t, err, "candidate write denied")
	runs, listErr := store.ListRuns(context.Background(), ai.RunQuery{Limit: 1})
	require.NoError(t, listErr)
	require.Equal(t, ai.RunFailed, runs[0].Status)
}

func TestJSAnalyzeCacheIsProjectScoped(t *testing.T) {
	model := &fakeCompleter{result: ai.CompletionResult{Content: `{"endpoints":[]}`}}
	svc, store, _, _ := newTestService(t, model)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p2", Name: "p2", CreatedAt: time.Now()}))
	for _, projectID := range []string{"p1", "p2"} {
		result, err := svc.AnalyzeJSEndpoints(context.Background(), ai.JSAPIAnalyzeRequest{
			ProjectID: projectID, BaseOrigin: "https://app.example.com", Sources: jsSources(),
		})
		require.NoError(t, err)
		require.False(t, result.Run.CacheHit)
	}
	require.Equal(t, 2, model.calls)
}

func TestJSAnalyzeDisabled(t *testing.T) {
	model := &fakeCompleter{}
	assets := storagetest.Open(t)
	svc := ai.NewService(storagetest.Open(t), assets, assets, func(ai.Config) (ai.Completer, error) { return model, nil })
	_, err := svc.AnalyzeJSEndpoints(context.Background(), ai.JSAPIAnalyzeRequest{
		ProjectID: "p1", Sources: jsSources(),
	})
	require.ErrorIs(t, err, ai.ErrDisabled)
	require.Zero(t, model.calls)
}
