package scheduler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/capability/capabilitytest"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/target"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type blockingRecipePhase struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingRecipePhase) Capability() string { return "service_fingerprint" }
func (b *blockingRecipePhase) Execute(ctx context.Context, _ *model.Job, _ model.EmitFunc) error {
	close(b.started)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-b.release:
		return nil
	}
}

// mixedJobExecutor fails exactly one batch of one input and returns nil for the
// other 99 batches, producing the 1 failed / 99 done job mix.
type mixedJobExecutor struct{ bad string }

func (m *mixedJobExecutor) Capability() string { return "port_scan" }
func (m *mixedJobExecutor) Execute(_ context.Context, job *model.Job, _ model.EmitFunc) error {
	var targets []model.PortTarget
	if err := json.Unmarshal(job.Inputs, &targets); err != nil {
		return err
	}
	for _, t := range targets {
		if t.Host == m.bad {
			return fmt.Errorf("target %s is down", t.Host)
		}
	}
	return nil
}

// noopExecutor is a test executor that always succeeds without emitting
// anything; recipes that can't be driven in isolation use it for required
// phases that are not the phase under test.
type noopExecutor struct{ capability string }

func (n noopExecutor) Capability() string                                        { return n.capability }
func (n noopExecutor) Execute(context.Context, *model.Job, model.EmitFunc) error { return nil }

func persistRecipeTemplate(t *testing.T, store *storage.Store, tmpl *pipeline.Template, rawTargets []string) *planner.Plan {
	t.Helper()
	ctx := context.Background()
	targets, skipped := target.Parse(rawTargets)
	require.Empty(t, skipped)
	plan, err := planner.New(mapcidr.New()).Plan(planner.Request{
		ProjectID: "p1", Name: "recipe-failure", Template: tmpl, Preset: "normal",
		Targets:     targets,
		Enforcement: &policy.Enforcement{Egress: &policy.EgressRules{}},
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateTargetSet(ctx, plan.TargetSet, plan.Targets))
	require.NoError(t, store.CreateScan(ctx, plan.Scan))
	for _, st := range plan.Stages {
		require.NoError(t, store.CreateStage(ctx, st))
	}
	return plan
}

func TestRecipeRequiredFailureCancelsDownstream(t *testing.T) {
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "recipe-required"}))
	tmpl := &pipeline.Template{Name: "required", Stages: []pipeline.StageTemplate{
		{Name: "port", Capability: "port_scan", Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"}}},
		{Name: "http", Capability: "http_probe", Inputs: []pipeline.InputEdge{{From: "port", Convert: "port_records_to_probe_targets"}}},
	}}
	plan := persistRecipeTemplate(t, store, tmpl, []string{"example.com"})
	execs := map[string]model.Executor{
		"port_scan":  exec.Port(errPortScanner{}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
	}
	sc := runScanToTerminal(t, store, execs)
	require.Equal(t, plan.Scan.ID, sc.ID)
	require.Equal(t, model.ScanFailed, sc.Status)
	stages, err := store.ListStages(context.Background(), sc.ID)
	require.NoError(t, err)
	require.Equal(t, model.StageFailed, stages[0].Status)
	require.Equal(t, model.StageCancelled, stages[1].Status)
}

func TestRecipeOptionalFailureContinues(t *testing.T) {
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "recipe-optional"}))
	tmpl := &pipeline.Template{Name: "optional", Stages: []pipeline.StageTemplate{
		{Name: "port", Capability: "port_scan", Optional: true, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"}}},
		{Name: "http", Capability: "http_probe", Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_probe_targets"}}},
	}}
	persistRecipeTemplate(t, store, tmpl, []string{"example.com"})
	execs := map[string]model.Executor{
		"port_scan":  exec.Port(errPortScanner{}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
	}
	sc := runScanToTerminal(t, store, execs)
	require.Equal(t, model.ScanCompleted, sc.Status)
	stages, err := store.ListStages(context.Background(), sc.ID)
	require.NoError(t, err)
	require.Equal(t, model.StageFailed, stages[0].Status)
	require.Equal(t, model.StageDone, stages[1].Status)
}

func TestRecipeDoesNotStartLaterPhasesEarly(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	q := queue.New(store, queue.WithLeaseTTL(2*time.Second))
	block := &blockingRecipePhase{started: make(chan struct{}), release: make(chan struct{})}
	execs := map[string]model.Executor{
		"port_scan": exec.Port(&capabilitytest.FakePortScanner{Results: []capability.PortResult{
			{IP: "203.0.113.1", Port: 443, Proto: "tcp", TLS: true},
		}}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"service_fingerprint": block,
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{Results: []capability.ProbeResult{
			{URL: "https://203.0.113.1", HostIP: "203.0.113.1", Port: "443", Scheme: "https", StatusCode: 200},
		}}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
		"tls_inspect": exec.TLS(&capabilitytest.FakeTLSInspector{Results: []capability.TLSResult{
			{Host: "203.0.113.1", Port: "443", FingerprintSHA256: strings.Repeat("c", 64)},
		}}, exec.TLSQuery(policy.ExecutionPolicy{}, policy.TLSOptions{})).WithOutputs(store),
	}
	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 10 * time.Millisecond}, nil).WithCancels(reg)
	pool := worker.New(q, execs, mergerEmit(store), worker.Config{
		Owner: "w", PollInterval: 10 * time.Millisecond, LeaseTTL: 2 * time.Second,
	}, nil).WithCancels(reg)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _ = sch.Run(ctx) }()
	go func() { _ = pool.Run(ctx) }()

	targets, skipped := target.Parse([]string{"203.0.113.1"})
	require.Empty(t, skipped)
	plan, err := planner.New(mapcidr.New()).Plan(planner.Request{
		ProjectID: "p1", Name: "fixed", Pipeline: "service_scan", Preset: "normal",
		Targets:     targets,
		Enforcement: &policy.Enforcement{Egress: &policy.EgressRules{}},
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateTargetSet(ctx, plan.TargetSet, plan.Targets))
	require.NoError(t, store.CreateScan(ctx, plan.Scan))
	for _, st := range plan.Stages {
		require.NoError(t, store.CreateStage(ctx, st))
	}

	select {
	case <-block.started:
	case <-time.After(5 * time.Second):
		t.Fatal("fingerprint phase did not start")
	}
	stages, err := store.ListStages(ctx, plan.Scan.ID)
	require.NoError(t, err)
	byName := map[string]model.StageStatus{}
	for _, st := range stages {
		byName[st.Name] = st.Status
	}
	require.Equal(t, model.StageDone, byName["port"])
	require.Equal(t, model.StageRunning, byName["fingerprint"])
	require.Equal(t, model.StagePending, byName["http"], "http must not overtake a blocked phase")
	require.Equal(t, model.StagePending, byName["tls"], "tls must not overtake a blocked phase")
	close(block.release)

	require.Eventually(t, func() bool {
		sc, err := store.GetScan(ctx, plan.Scan.ID)
		return err == nil && sc.Status.Terminal()
	}, 8*time.Second, 20*time.Millisecond)
	sc, err := store.GetScan(ctx, plan.Scan.ID)
	require.NoError(t, err)
	require.Equal(t, model.ScanCompleted, sc.Status)

	events, err := store.ListEvents(ctx, plan.Scan.ID, 0, 200)
	require.NoError(t, err)
	var started, finished []string
	for _, ev := range events {
		stage, _ := ev.Payload["stage"].(string)
		switch ev.Type {
		case scheduler.EvStageStarted:
			started = append(started, stage)
		case scheduler.EvStageDone:
			finished = append(finished, stage)
		}
	}
	require.Equal(t, []string{"port", "fingerprint", "brute", "http", "tls"}, started)
	require.Equal(t, started, finished, "each phase finishes before the next starts")
}

func TestRecipeLaterRequiredPhaseFailureSettlesFailed(t *testing.T) {
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "recipe-later"}))
	tmpl := &pipeline.Template{Name: "later", Stages: []pipeline.StageTemplate{
		{Name: "resolve", Capability: pipeline.CapResolve, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_resolve_names"}}},
		{Name: "port", Capability: pipeline.CapPortScan, Inputs: []pipeline.InputEdge{{From: "resolve", Convert: "resolve_records_to_port_targets"}}},
		{Name: "http", Capability: pipeline.CapHTTPProbe, Inputs: []pipeline.InputEdge{{From: "port", Convert: "port_records_to_probe_targets"}}},
	}}
	persistRecipeTemplate(t, store, tmpl, []string{"example.com"})
	execs := map[string]model.Executor{
		"resolve": exec.Resolve(&capabilitytest.FakeResolver{Results: map[string]capability.ResolveResult{
			"example.com": {IPs: []string{"203.0.113.1"}, CNAME: "", Wildcard: false},
		}}, exec.ResolveQuery(policy.ExecutionPolicy{}, policy.DNSOptions{})).WithOutputs(store),
		"port_scan":  exec.Port(errPortScanner{}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
	}
	sc := runScanToTerminal(t, store, execs)
	require.Equal(t, model.ScanFailed, sc.Status)
	stages, err := store.ListStages(context.Background(), sc.ID)
	require.NoError(t, err)
	byName := map[string]model.StageStatus{}
	for _, st := range stages {
		byName[st.Name] = st.Status
	}
	require.Equal(t, model.StageDone, byName["resolve"])
	require.Equal(t, model.StageFailed, byName["port"])
	require.Equal(t, model.StageCancelled, byName["http"])

	events, err := store.ListEvents(context.Background(), sc.ID, 0, 200)
	require.NoError(t, err)
	var failedEvent *model.ScanEvent
	for i := range events {
		if events[i].Type == scheduler.EvScanFailed {
			failedEvent = events[i]
			break
		}
	}
	require.NotNil(t, failedEvent)
	require.Equal(t, string(model.ScanFailed), failedEvent.Payload["status"])
	require.Contains(t, failedEvent.Payload["error"].(string), "required")
	for _, ev := range events {
		require.NotEqual(t, scheduler.EvScanCompleted, ev.Type)
	}
}

func TestRecipeMixedJobFailureStillFailsRequiredStage(t *testing.T) {
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "recipe-mixed"}))
	targets := make([]string, 0, 100)
	for i := 0; i < 100; i++ {
		targets = append(targets, fmt.Sprintf("ok%02d.example.com", i))
	}
	targets[0] = "fail.example.com"
	tmpl := &pipeline.Template{Name: "mixed", Stages: []pipeline.StageTemplate{
		{Name: "port", Capability: pipeline.CapPortScan, Batch: 1, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"}}},
	}}
	persistRecipeTemplate(t, store, tmpl, targets)
	execs := map[string]model.Executor{
		"port_scan": &mixedJobExecutor{bad: "fail.example.com"},
	}
	sc := runScanToTerminal(t, store, execs)
	require.Equal(t, model.ScanFailed, sc.Status)
	stages, err := store.ListStages(context.Background(), sc.ID)
	require.NoError(t, err)
	require.Len(t, stages, 1)
	require.Equal(t, model.StageFailed, stages[0].Status)
	counts, err := store.CountJobsByStage(context.Background(), stages[0].ID)
	require.NoError(t, err)
	require.Equal(t, int(1), counts.Failed)
	require.Equal(t, int(99), counts.Done)

	events, err := store.ListEvents(context.Background(), sc.ID, 0, 200)
	require.NoError(t, err)
	var failedEvent *model.ScanEvent
	for i := range events {
		if events[i].Type == scheduler.EvScanFailed {
			failedEvent = events[i]
			break
		}
	}
	require.NotNil(t, failedEvent)
	require.Equal(t, float64(1), failedEvent.Payload["failed"])
	require.Equal(t, float64(99), failedEvent.Payload["done"])
}

func TestRecipeOptionalFailureSettlesCompleted(t *testing.T) {
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "recipe-optional-partial"}))
	tmpl := &pipeline.Template{Name: "optional-partial", Stages: []pipeline.StageTemplate{
		{Name: "port", Capability: pipeline.CapPortScan, Optional: true, Batch: 1, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"}}},
		{Name: "http", Capability: pipeline.CapHTTPProbe, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_probe_targets"}}},
	}}
	persistRecipeTemplate(t, store, tmpl, []string{"fail.example.com"})
	execs := map[string]model.Executor{
		"port_scan":  exec.Port(errPortScanner{}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
	}
	sc := runScanToTerminal(t, store, execs)
	require.Equal(t, model.ScanCompleted, sc.Status)
	stages, err := store.ListStages(context.Background(), sc.ID)
	require.NoError(t, err)
	require.Equal(t, model.StageFailed, stages[0].Status)
	require.Equal(t, model.StageDone, stages[1].Status)

	events, err := store.ListEvents(context.Background(), sc.ID, 0, 200)
	require.NoError(t, err)
	var completed *model.ScanEvent
	for i := range events {
		if events[i].Type == scheduler.EvScanCompleted {
			completed = events[i]
			break
		}
	}
	require.NotNil(t, completed)
	require.Equal(t, string(model.ScanCompleted), completed.Payload["status"])
}

func TestRecipeOnFailureContinueSettlesCompleted(t *testing.T) {
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "recipe-continue"}))
	tmpl := &pipeline.Template{Name: "continue", Stages: []pipeline.StageTemplate{
		{Name: "port", Capability: pipeline.CapPortScan, OnFailure: "continue",
			Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"}}},
		{Name: "http", Capability: pipeline.CapHTTPProbe, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_probe_targets"}}},
	}}
	persistRecipeTemplate(t, store, tmpl, []string{"fail.example.com"})
	execs := map[string]model.Executor{
		"port_scan":  exec.Port(errPortScanner{}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
	}
	sc := runScanToTerminal(t, store, execs)
	require.Equal(t, model.ScanCompleted, sc.Status)
	stages, err := store.ListStages(context.Background(), sc.ID)
	require.NoError(t, err)
	require.Equal(t, model.StageFailed, stages[0].Status)
	require.Equal(t, model.StageDone, stages[1].Status)
}
