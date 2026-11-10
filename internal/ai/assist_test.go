package ai_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

type fakeAgentStep struct {
	proposal *ai.ActionProposal
	output   string
}

type fakeAssistFactory struct {
	mu          sync.Mutex
	steps       []fakeAgentStep
	interrupts  map[string]string
	runCalls    int
	resumeCalls int
}

func (f *fakeAssistFactory) New(_ context.Context, req ai.AssistAgentRequest) (ai.AssistAgent, error) {
	return &fakeAssistAgent{factory: f, tools: req.Tools}, nil
}

func (f *fakeAssistFactory) calls() (runs, resumes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runCalls, f.resumeCalls
}

type fakeAssistAgent struct {
	factory *fakeAssistFactory
	tools   ai.AssistTools
}

func (a *fakeAssistAgent) Run(ctx context.Context, _ string) (ai.AssistTurn, error) {
	a.factory.mu.Lock()
	a.factory.runCalls++
	if len(a.factory.steps) == 0 {
		a.factory.mu.Unlock()
		return ai.AssistTurn{ModelCalls: 1, InputTokens: 10, OutputTokens: 5, Output: "done"}, nil
	}
	step := a.factory.steps[0]
	a.factory.steps = a.factory.steps[1:]
	a.factory.mu.Unlock()
	turn := ai.AssistTurn{ModelCalls: 1, InputTokens: 10, OutputTokens: 5, Output: step.output}
	if step.proposal == nil {
		return turn, nil
	}
	action, err := a.tools.Propose(ctx, *step.proposal)
	if err != nil {
		return turn, err
	}
	turn.PendingActionID = action.ID
	turn.InterruptID = "interrupt-" + action.ID
	a.factory.mu.Lock()
	if a.factory.interrupts == nil {
		a.factory.interrupts = map[string]string{}
	}
	a.factory.interrupts[turn.InterruptID] = action.ID
	a.factory.mu.Unlock()
	return turn, nil
}

func (a *fakeAssistAgent) Resume(ctx context.Context, interruptID string, approved bool) (ai.AssistTurn, error) {
	a.factory.mu.Lock()
	a.factory.resumeCalls++
	actionID := a.factory.interrupts[interruptID]
	a.factory.mu.Unlock()
	if actionID == "" {
		return ai.AssistTurn{}, errors.New("unknown interrupt")
	}
	if _, err := a.tools.ResolveProposal(ctx, actionID, approved); err != nil {
		return ai.AssistTurn{}, err
	}
	return ai.AssistTurn{ModelCalls: 1, InputTokens: 10, OutputTokens: 5, Output: "approval recorded"}, nil
}

type fakeReconRunner struct {
	mu           sync.Mutex
	starts       int
	waits        int
	cancels      int
	validations  int
	waitStarted  chan struct{}
	waitRelease  chan struct{}
	waitStartOne sync.Once
}

func (r *fakeReconRunner) Validate(_ context.Context, action *ai.Action) error {
	r.mu.Lock()
	r.validations++
	r.mu.Unlock()
	for _, target := range action.Targets {
		if target == "evil.test" || target == "10.0.0.0/8" {
			return errors.New("target is outside project scope")
		}
	}
	return nil
}

func (r *fakeReconRunner) Start(context.Context, *ai.Action) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.starts++
	return "scan-ai-" + time.Now().Format("150405.000000") + "-" + string(rune('a'+r.starts)), nil
}

func (r *fakeReconRunner) Wait(ctx context.Context, action *ai.Action) (*ai.ActionResult, error) {
	r.mu.Lock()
	r.waits++
	r.mu.Unlock()
	if r.waitStarted != nil {
		r.waitStartOne.Do(func() { close(r.waitStarted) })
	}
	if r.waitRelease != nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-r.waitRelease:
		}
	}
	return &ai.ActionResult{
		ScanID: action.ReconRunID, Status: "completed", AssetTotal: 1,
		AssetCounts: map[string]int{"url": 1}, Assets: []ai.ActionAsset{{ID: "new-asset", Type: "url", Value: "https://example.test/api"}},
	}, nil
}

func (r *fakeReconRunner) Cancel(context.Context, string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancels++
	return nil
}

func (r *fakeReconRunner) counts() (starts, waits, cancels int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.starts, r.waits, r.cancels
}

func assistProposal(capability, target string) *ai.ActionProposal {
	return &ai.ActionProposal{
		Capability: capability, Targets: []string{target}, Rate: "normal",
		Reason: "existing evidence shows a coverage gap", EvidenceRefs: []string{"asset:a1"},
	}
}

func newAssistTestService(t *testing.T, factory *fakeAssistFactory, runner *fakeReconRunner) (*ai.Service, *mem.AIStore) {
	t.Helper()
	svc, _, store, _ := newTestService(t, &fakeCompleter{})
	svc.WithAssist(runner, factory.New, store)
	return svc, store
}

func waitRunStatus(t *testing.T, store *mem.AIStore, runID string, status ai.RunStatus) *ai.Run {
	t.Helper()
	var run *ai.Run
	require.Eventually(t, func() bool {
		var err error
		run, err = store.GetRun(context.Background(), runID)
		return err == nil && run.Status == status
	}, 3*time.Second, 10*time.Millisecond)
	return run
}

func TestAssistApprovalTwoRoundsAndResultCollection(t *testing.T) {
	factory := &fakeAssistFactory{steps: []fakeAgentStep{
		{proposal: assistProposal("crawl", "https://example.test")},
		{proposal: assistProposal("web", "https://example.test")},
	}}
	runner := &fakeReconRunner{}
	svc, store := newAssistTestService(t, factory, runner)
	ctx := context.Background()

	first, err := svc.StartAssist(ctx, "a1")
	require.NoError(t, err)
	require.Equal(t, ai.RunWaitingApproval, first.Run.Status)
	require.Len(t, first.Actions, 1)
	starts, _, _ := runner.counts()
	require.Zero(t, starts, "approval must precede scan creation")

	decided, err := svc.DecideAction(ctx, first.Actions[0].ID, true)
	require.NoError(t, err)
	require.Equal(t, ai.RunWaitingAction, decided.Run.Status)
	_, err = svc.DecideAction(ctx, first.Actions[0].ID, true)
	require.ErrorIs(t, err, ai.ErrActionConflict)
	secondRun := waitRunStatus(t, store, first.Run.ID, ai.RunWaitingApproval)
	require.Equal(t, 1, secondRun.ActionRound)
	actions, err := svc.ListActions(ctx, ai.ActionQuery{RunID: first.Run.ID, Limit: 10})
	require.NoError(t, err)
	require.Len(t, actions, 2)
	require.Equal(t, 2, actions[1].Round)

	_, err = svc.DecideAction(ctx, actions[1].ID, true)
	require.NoError(t, err)
	completed := waitRunStatus(t, store, first.Run.ID, ai.RunCompleted)
	require.Equal(t, 2, completed.ActionRound)
	require.Equal(t, 4, completed.ModelCalls)
	require.Equal(t, 40, completed.InputTokens)
	require.Equal(t, 20, completed.OutputTokens)
	starts, waits, cancels := runner.counts()
	require.Equal(t, 2, starts)
	require.Equal(t, 2, waits)
	require.Zero(t, cancels)
	actions, err = svc.ListActions(ctx, ai.ActionQuery{RunID: first.Run.ID, Limit: 10})
	require.NoError(t, err)
	for _, action := range actions {
		require.Equal(t, ai.ActionDone, action.Status)
		require.NotEmpty(t, action.ReconRunID)
		require.Contains(t, string(action.ResultSummary), "new-asset")
	}
}

func TestCancelAssistDoesNotCancelIndependentScanOrCallModel(t *testing.T) {
	factory := &fakeAssistFactory{steps: []fakeAgentStep{{proposal: assistProposal("crawl", "https://example.test")}}}
	runner := &fakeReconRunner{waitStarted: make(chan struct{}), waitRelease: make(chan struct{})}
	svc, store := newAssistTestService(t, factory, runner)
	ctx := context.Background()
	first, err := svc.StartAssist(ctx, "a1")
	require.NoError(t, err)
	_, err = svc.DecideAction(ctx, first.Actions[0].ID, true)
	require.NoError(t, err)
	select {
	case <-runner.waitStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("runner did not start waiting")
	}
	run, err := store.GetRun(ctx, first.Run.ID)
	require.NoError(t, err)
	require.Equal(t, ai.RunWaitingAction, run.Status)
	require.Equal(t, 2, run.ModelCalls, "scan wait must not invoke the model")
	runs, resumes := factory.calls()
	require.Equal(t, 1, runs)
	require.Equal(t, 1, resumes)

	_, err = svc.CancelRun(ctx, run.ID)
	require.NoError(t, err)
	close(runner.waitRelease)
	waitRunStatus(t, store, run.ID, ai.RunCancelled)
	_, waits, cancels := runner.counts()
	require.Equal(t, 1, waits)
	require.Zero(t, cancels, "AI cancellation must not cancel the scan")
	runs, _ = factory.calls()
	require.Equal(t, 1, runs, "cancelled wait must not start another model round")
}

func TestAssistRejectsScopeAndDeduplicatesBeforeExecution(t *testing.T) {
	factory := &fakeAssistFactory{steps: []fakeAgentStep{{proposal: assistProposal("crawl", "evil.test")}}}
	runner := &fakeReconRunner{}
	svc, store := newAssistTestService(t, factory, runner)
	_, err := svc.StartAssist(context.Background(), "a1")
	require.ErrorIs(t, err, ai.ErrOutOfScope)
	run, err := store.ListRuns(context.Background(), ai.RunQuery{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, ai.RunFailed, run[0].Status)
	starts, _, _ := runner.counts()
	require.Zero(t, starts)

	factory = &fakeAssistFactory{steps: []fakeAgentStep{
		{proposal: assistProposal("crawl", "https://example.test")},
		{proposal: assistProposal("crawl", "https://example.test")},
	}}
	svc, _ = newAssistTestService(t, factory, runner)
	// Both runs share the same project and persistence, as they do in production.
	first, err := svc.StartAssist(context.Background(), "a1")
	require.NoError(t, err)
	require.Len(t, first.Actions, 1)
	_, err = svc.StartAssist(context.Background(), "a1")
	require.ErrorIs(t, err, ai.ErrActionExists)
	starts, _, _ = runner.counts()
	require.Zero(t, starts)
}

func TestAssistRejectionCompletesWithoutScan(t *testing.T) {
	factory := &fakeAssistFactory{steps: []fakeAgentStep{{proposal: assistProposal("crawl", "https://example.test")}}}
	runner := &fakeReconRunner{}
	svc, _ := newAssistTestService(t, factory, runner)
	first, err := svc.StartAssist(context.Background(), "a1")
	require.NoError(t, err)
	result, err := svc.DecideAction(context.Background(), first.Actions[0].ID, false)
	require.NoError(t, err)
	require.Equal(t, ai.RunCompleted, result.Run.Status)
	require.Equal(t, ai.ActionRejected, result.Actions[0].Status)
	starts, _, cancels := runner.counts()
	require.Zero(t, starts)
	require.Zero(t, cancels)
}
