package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
)

type captureCompleter struct {
	mu       sync.Mutex
	requests []ai.CompletionRequest
	result   ai.CompletionResult
}

func (c *captureCompleter) Complete(_ context.Context, req ai.CompletionRequest) (ai.CompletionResult, error) {
	c.mu.Lock()
	c.requests = append(c.requests, req)
	c.mu.Unlock()
	return c.result, nil
}

func (c *captureCompleter) request(t *testing.T) ai.CompletionRequest {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	require.NotEmpty(t, c.requests)
	return c.requests[len(c.requests)-1]
}

func TestModelEvidenceRedactsAssetAndJS(t *testing.T) {
	const (
		urlSecret    = "url-secret-sentinel"
		headerSecret = "header-secret-sentinel"
		jsSecret     = "js-secret-sentinel"
	)
	model := &captureCompleter{}
	svc, store, _, a := newTestService(t, model)
	a.Attrs = map[string]any{
		"url":     "https://user:" + urlSecret + "@app.example.com/a?token=" + urlSecret + "&page=1",
		"headers": map[string]any{"Authorization": headerSecret, "Cookie": "session=" + headerSecret},
		"nested":  []any{"api_key=" + headerSecret, "ordinary-value"},
	}
	require.NoError(t, store.UpsertAsset(context.Background(), a))
	model.result = ai.CompletionResult{Content: validModelResponse(a.ID)}
	_, err := svc.AnalyzeAsset(context.Background(), a.ID)
	require.NoError(t, err)
	request := model.request(t)
	require.NotContains(t, request.Input, urlSecret)
	require.NotContains(t, request.Input, headerSecret)
	require.Contains(t, request.Input, ai.Redacted)
	require.Contains(t, request.Input, "ordinary-value")

	model.result = ai.CompletionResult{Content: `{"endpoints":[]}`}
	_, err = svc.AnalyzeJSEndpoints(context.Background(), ai.JSAPIAnalyzeRequest{
		ProjectID: "p1", BaseOrigin: "https://app.example.com",
		Sources: []ai.JSSource{{
			URL:     "https://app.example.com/main.js?sig=" + urlSecret,
			Content: "const apiKey = '" + jsSecret + "';\nAuthorization: " + headerSecret + "\nfetch('/api')",
		}},
	})
	require.NoError(t, err)
	request = model.request(t)
	require.NotContains(t, request.Input, urlSecret)
	require.NotContains(t, request.Input, headerSecret)
	require.NotContains(t, request.Input, jsSecret)
	require.Contains(t, request.Input, "fetch('/api')")
}

type slowCompleter struct {
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
	once    sync.Once
	result  ai.CompletionResult
}

func (c *slowCompleter) Complete(ctx context.Context, _ ai.CompletionRequest) (ai.CompletionResult, error) {
	c.calls.Add(1)
	c.once.Do(func() { close(c.started) })
	select {
	case <-c.release:
		return c.result, nil
	case <-ctx.Done():
		return ai.CompletionResult{}, ctx.Err()
	}
}

func TestAnalyzeSingleflightAndOriginalJSHash(t *testing.T) {
	model := &slowCompleter{started: make(chan struct{}), release: make(chan struct{})}
	svc, _, _, a := newTestService(t, model)
	model.result = ai.CompletionResult{Content: validModelResponse(a.ID)}
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.AnalyzeAsset(context.Background(), a.ID)
			errs <- err
		}()
	}
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("model did not start")
	}
	close(model.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Equal(t, int32(1), model.calls.Load())

	jsModel := &fakeCompleter{result: ai.CompletionResult{Content: `{"endpoints":[]}`}}
	jsSvc, _ := newJSTestService(t, jsModel)
	prefix := strings.Repeat("a", 24<<10)
	for _, suffix := range []string{"first-tail", "second-tail"} {
		_, err := jsSvc.AnalyzeJSEndpoints(context.Background(), ai.JSAPIAnalyzeRequest{
			ProjectID: "p1", BaseOrigin: "https://app.example.com",
			Sources: []ai.JSSource{{URL: "https://app.example.com/main.js", Content: prefix + suffix}},
		})
		require.NoError(t, err)
	}
	require.Equal(t, 2, jsModel.calls, "a change after the prompt truncation point must miss cache")
}

func TestCancelAnalyzeRunInterruptsModelWithoutInsight(t *testing.T) {
	model := &slowCompleter{started: make(chan struct{}), release: make(chan struct{})}
	svc, store, _, a := newTestService(t, model)
	done := make(chan error, 1)
	go func() {
		_, err := svc.AnalyzeAsset(context.Background(), a.ID)
		done <- err
	}()
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("model did not start")
	}
	runs, err := store.ListRuns(context.Background(), ai.RunQuery{AssetID: a.ID, Limit: 1})
	require.NoError(t, err)
	require.Len(t, runs, 1)
	cancelled, err := svc.CancelRun(context.Background(), runs[0].ID)
	require.NoError(t, err)
	require.Equal(t, ai.RunCancelled, cancelled.Status)
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("model call was not cancelled")
	}
	stored, err := store.GetRun(context.Background(), runs[0].ID)
	require.NoError(t, err)
	require.Equal(t, ai.RunCancelled, stored.Status)
	insights, err := store.ListInsights(context.Background(), ai.InsightQuery{AssetID: a.ID, Limit: 10})
	require.NoError(t, err)
	require.Empty(t, insights)
}

func TestChatUserIsolationAndApprovalOwnership(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{{Content: `{"answer":"private answer"}`}}}
	svc, store, _, _ := newTestService(t, model)
	svc.WithChatExecutor(&fakeChatExec{})
	alice := ai.WithPrincipal(context.Background(), ai.Principal{UserID: "alice", Role: "admin"})
	bob := ai.WithPrincipal(context.Background(), ai.Principal{UserID: "bob", Role: "admin"})
	res, err := svc.Chat(alice, ai.ChatRequest{ProjectID: "p1", Message: "private question"})
	require.NoError(t, err)
	messages, err := svc.ChatHistoryForProject(alice, "p1", "", 10)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	otherMessages, err := svc.ChatHistoryForProject(bob, "p1", "", 10)
	require.NoError(t, err)
	require.Empty(t, otherMessages)
	_, err = svc.GetRun(bob, res.Run.ID)
	require.ErrorIs(t, err, ai.ErrActionConflict)
	_, err = svc.CancelRun(bob, res.Run.ID)
	require.ErrorIs(t, err, ai.ErrActionConflict)
	deleted, err := svc.ClearChatForProject(bob, "p1", "")
	require.NoError(t, err)
	require.Zero(t, deleted)
	require.NoError(t, store.DeleteProject(context.Background(), "p1"))
	messages, err = svc.ChatHistoryForProject(alice, "p1", "", 10)
	require.NoError(t, err)
	require.Empty(t, messages, "project deletion must cascade scoped transcripts")

	writeModel := &scriptedCompleter{results: []ai.CompletionResult{{Content: `{"tool":"create_schedule","args":{"project_id":"p1","targets":["https://example.com/?token=approval-secret"],"cron":"0 3 * * *"}}`}}}
	writeSvc, _, _, _ := newTestService(t, writeModel)
	exec := &fakeChatExec{result: `{"schedule_id":"sch1"}`}
	writeSvc.WithChatExecutor(exec)
	pending, err := writeSvc.Chat(alice, ai.ChatRequest{ProjectID: "p1", Message: "create it"})
	require.NoError(t, err)
	require.NotNil(t, pending.PendingAction)
	serialized, err := json.Marshal(pending)
	require.NoError(t, err)
	require.NotContains(t, string(serialized), "approval-secret")
	require.NotContains(t, string(serialized), "tool_args")
	_, err = writeSvc.GetAction(bob, pending.PendingAction.ID)
	require.ErrorIs(t, err, ai.ErrActionConflict)
	_, err = writeSvc.DecideAction(bob, pending.PendingAction.ID, true)
	require.ErrorIs(t, err, ai.ErrActionConflict)
	require.Empty(t, exec.calls)
}

func TestChatMaxTurnsBudgetAndEstimatedUsage(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{{Content: `{"tool":"search_assets","args":{"type":"secret"}}`}}}
	exec := &fakeChatExec{result: `{"token":"tool-secret","total":1}`}
	svc, store, _, _ := newTestService(t, model)
	svc.WithChatExecutor(exec)
	_, err := svc.Chat(context.Background(), ai.ChatRequest{ProjectID: "p1", Message: "loop"})
	require.ErrorIs(t, err, ai.ErrMaxTurns)
	require.Equal(t, 6, model.calls)
	runs, err := store.ListRuns(context.Background(), ai.RunQuery{Limit: 1})
	require.NoError(t, err)
	require.Equal(t, ai.RunFailed, runs[0].Status)
	require.Equal(t, "max_turns_exceeded", runs[0].Error)
	require.Positive(t, runs[0].InputTokens)
	require.Positive(t, runs[0].OutputTokens)
	require.Equal(t, "estimated", runs[0].TokenUsageSource)
	for _, call := range model.reqs {
		require.NotContains(t, call.Input, "tool-secret")
	}

	zero := &fakeCompleter{}
	limited, _, _, _ := newTestService(t, zero)
	limited.WithChatExecutor(&fakeChatExec{})
	_, err = limited.Chat(context.Background(), ai.ChatRequest{ProjectID: "p1", Message: strings.Repeat("x", 17<<10)})
	require.ErrorIs(t, err, ai.ErrInvalidInput)
	require.Zero(t, zero.calls)
}

type blockingChatExec struct {
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (e *blockingChatExec) Execute(ctx context.Context, _, _ string, _ json.RawMessage) (string, error) {
	e.calls.Add(1)
	e.once.Do(func() { close(e.started) })
	select {
	case <-e.release:
		return `{"ok":true}`, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

type zeroUsageAgent struct{}

func (zeroUsageAgent) Run(context.Context, string) (ai.AssistTurn, error) {
	return ai.AssistTurn{ModelCalls: 1, Output: "done"}, nil
}
func (zeroUsageAgent) Resume(context.Context, string, bool) (ai.AssistTurn, error) {
	return ai.AssistTurn{}, errors.New("not implemented")
}

func TestAssistEstimatesMissingUsage(t *testing.T) {
	svc, store, _, a := newTestService(t, &fakeCompleter{})
	factory := func(context.Context, ai.AssistAgentRequest) (ai.AssistAgent, error) {
		return zeroUsageAgent{}, nil
	}
	svc.WithAssist(&fakeReconRunner{}, factory, store)
	result, err := svc.StartAssist(context.Background(), a.ID)
	require.NoError(t, err)
	require.Equal(t, ai.RunCompleted, result.Run.Status)
	require.Positive(t, result.Run.InputTokens)
	require.Positive(t, result.Run.OutputTokens)
	require.Equal(t, "estimated", result.Run.TokenUsageSource)
}

func TestRecoverMarksActiveRunsInterrupted(t *testing.T) {
	svc, store, _, _ := newTestService(t, &fakeCompleter{})
	run := &ai.Run{ID: "air_recovery", ProjectID: "p1", Kind: ai.KindServiceInsight, Status: ai.RunRunning, CreatedAt: time.Now()}
	require.NoError(t, store.CreateRun(context.Background(), run))
	require.NoError(t, svc.RecoverAssist(context.Background()))
	stored, err := store.GetRun(context.Background(), run.ID)
	require.NoError(t, err)
	require.Equal(t, ai.RunInterrupted, stored.Status)
	require.NotNil(t, stored.FinishedAt)
}

func TestConcurrentChatApprovalExecutesOnce(t *testing.T) {
	model := &scriptedCompleter{results: []ai.CompletionResult{{Content: `{"tool":"recon_start","args":{"targets":["example.com"]}}`}}}
	svc, _, _, _ := newTestService(t, model)
	exec := &blockingChatExec{started: make(chan struct{}), release: make(chan struct{})}
	svc.WithChatExecutor(exec)
	ctx := context.Background()
	pending, err := svc.Chat(ctx, ai.ChatRequest{ProjectID: "p1", Message: "scan"})
	require.NoError(t, err)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.DecideAction(ctx, pending.PendingAction.ID, true)
			errs <- err
		}()
	}
	select {
	case <-exec.started:
	case <-time.After(5 * time.Second):
		t.Fatal("approved tool did not start")
	}
	close(exec.release)
	wg.Wait()
	close(errs)
	var successes int
	for err := range errs {
		if err == nil {
			successes++
		} else {
			require.True(t, errors.Is(err, ai.ErrActionConflict), err)
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, int32(1), exec.calls.Load())
}
