package scheduler_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/capability"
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

func persistRecipeTemplate(t *testing.T, store *storage.Store, tmpl *pipeline.Template, rawTargets []string) *planner.Plan {
	t.Helper()
	ctx := context.Background()
	targets, skipped := target.Parse(rawTargets)
	require.Empty(t, skipped)
	plan, err := planner.New(mapcidr.New()).Plan(planner.Request{
		ProjectID: "p1", Name: "recipe-failure", Template: tmpl, Preset: "normal",
		ExecutionMode: model.ExecutionRecipe, Targets: targets,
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
		"http_probe": exec.HTTP(&capability.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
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
		"http_probe": exec.HTTP(&capability.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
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
		"port_scan": exec.Port(&capability.FakePortScanner{Results: []capability.PortResult{
			{IP: "203.0.113.1", Port: 443, Proto: "tcp", TLS: true},
		}}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"service_fingerprint": block,
		"http_probe": exec.HTTP(&capability.FakeHTTPProber{Results: []capability.ProbeResult{
			{URL: "https://203.0.113.1", HostIP: "203.0.113.1", Port: "443", Scheme: "https", StatusCode: 200},
		}}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
		"tls_inspect": exec.TLS(&capability.FakeTLSInspector{Results: []capability.TLSResult{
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
		ExecutionMode: model.ExecutionRecipe, Targets: targets,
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
	require.Equal(t, model.ExecutionRecipe, sc.ExecutionMode)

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
	require.Equal(t, []string{"port", "fingerprint", "http", "tls"}, started)
	require.Equal(t, started, finished, "each phase finishes before the next starts")
}
