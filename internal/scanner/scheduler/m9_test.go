package scheduler_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/capability/capabilitytest"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/target"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
)

// errPortScanner always fails its scan.
type errPortScanner struct{}

func (errPortScanner) Scan(context.Context, capability.PortScanQuery, func(capability.PortResult) error) error {
	return errors.New("boom")
}

// persistPlanTmpl persists an explicit pipeline template (fixed recipes only;
// custom-pipeline specs are no longer planned).
func persistPlanTmpl(t *testing.T, store *storage.Store, tmpl *pipeline.Template, targets []string) *planner.Plan {
	t.Helper()
	ctx := context.Background()
	ts, skipped := target.Parse(targets)
	require.Empty(t, skipped)
	plan, err := planner.New(mapcidr.New()).Plan(planner.Request{
		ProjectID: "p1", Name: "m9", Template: tmpl, Preset: "normal", Targets: ts,
		Enforcement: &policy.Enforcement{Egress: &policy.EgressRules{}},
	})
	require.NoError(t, err)
	require.False(t, plan.RequiresConfirmation)
	require.NoError(t, store.CreateTargetSet(ctx, plan.TargetSet, plan.Targets))
	require.NoError(t, store.CreateScan(ctx, plan.Scan))
	for _, st := range plan.Stages {
		require.NoError(t, store.CreateStage(ctx, st))
	}
	return plan
}

func runScanToTerminal(t *testing.T, store *storage.Store, execs map[string]model.Executor) *model.Scan {
	t.Helper()
	q := queue.New(store, queue.WithLeaseTTL(2*time.Second))
	findings := count.NewStageFindings()
	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 10 * time.Millisecond}, nil).
		WithCancels(reg).WithFindings(findings)
	emit := contract.NewEmitFactory(store, store, findings, nil)
	pool := worker.New(q, execs, emit, worker.Config{
		Owner: "w", PollInterval: 10 * time.Millisecond, LeaseTTL: 2 * time.Second,
	}, nil).WithCancels(reg)

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _ = sch.Run(ctx) }()
	go func() { _ = pool.Run(ctx) }()

	var sc *model.Scan
	require.Eventually(t, func() bool {
		list, err := store.ListScans(context.Background(), model.ScanQuery{ProjectID: "p1"})
		if err != nil || len(list) == 0 {
			return false
		}
		sc = list[0]
		return sc.Status.Terminal()
	}, 10*time.Second, 20*time.Millisecond)
	return sc
}

// TestOnFailureContinueRunsDependents: a failed dependency does not cancel
// dependents.
func TestOnFailureContinueRunsDependents(t *testing.T) {
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "m9"}))

	tmpl := &pipeline.Template{Name: "onfail", Stages: []pipeline.StageTemplate{
		{Name: "port", Capability: "port_scan", OnFailure: "continue",
			Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"}}},
		{Name: "http", Capability: "http_probe",
			Inputs: []pipeline.InputEdge{{From: "port", Convert: "port_records_to_probe_targets"}}},
	}}
	persistPlanTmpl(t, store, tmpl, []string{"example.com"})

	execs := map[string]model.Executor{
		"port_scan":  exec.Port(errPortScanner{}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
	}
	sc := runScanToTerminal(t, store, execs)

	stages, err := store.ListStages(context.Background(), sc.ID)
	require.NoError(t, err)
	byName := map[string]*model.Stage{}
	for _, st := range stages {
		byName[st.Name] = st
	}
	require.Equal(t, model.StageFailed, byName["port"].Status)
	require.Equal(t, model.StageDone, byName["http"].Status, "on_failure=continue: dependent must run")
	require.Equal(t, model.ScanCompleted, sc.Status, "partial failure with a done stage settles completed")
}

// Default abort: a failed dependency cancels dependents.
func TestOnFailureAbortCancelsDependents(t *testing.T) {
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(context.Background(), &asset.Project{ID: "p1", Name: "m9"}))

	tmpl := &pipeline.Template{Name: "onfail-abort", Stages: []pipeline.StageTemplate{
		{Name: "port", Capability: "port_scan",
			Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"}}},
		{Name: "http", Capability: "http_probe",
			Inputs: []pipeline.InputEdge{{From: "port", Convert: "port_records_to_probe_targets"}}},
	}}
	persistPlanTmpl(t, store, tmpl, []string{"example.com"})

	execs := map[string]model.Executor{
		"port_scan":  exec.Port(errPortScanner{}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
	}
	sc := runScanToTerminal(t, store, execs)

	stages, err := store.ListStages(context.Background(), sc.ID)
	require.NoError(t, err)
	byName := map[string]*model.Stage{}
	for _, st := range stages {
		byName[st.Name] = st
	}
	require.Equal(t, model.StageFailed, byName["port"].Status)
	require.Equal(t, model.StageCancelled, byName["http"].Status, "abort: dependent must be cancelled")
	require.Equal(t, model.ScanFailed, sc.Status)
}
