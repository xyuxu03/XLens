package scheduler_test

import (
	"context"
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
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/target"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func persistPlan(t *testing.T, store *storage.Store, pipeline string, targets []string) *planner.Plan {
	t.Helper()
	ctx := context.Background()
	ts, skipped := target.Parse(targets)
	require.Empty(t, skipped)
	plan, err := planner.New(mapcidr.New()).Plan(planner.Request{
		ProjectID: "p1", Name: "test", Pipeline: pipeline, Preset: "normal", Targets: ts,
		// Scheduler tests drive local fixtures and TEST-NET addresses: egress
		// enforcement is explicitly permissive (scan-side guard, audit P0-2).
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

func mergerEmit(store *storage.Store) worker.EmitFactory {
	return func(_ context.Context, job *model.Job) (model.EmitFunc, error) {
		m := merger.New(store, merger.Config{
			ProjectID: "p1", ScanID: job.ScanID, StageID: job.StageID, Capability: job.Capability,
		}, nil)
		return func(ctx context.Context, f asset.Finding) error {
			_, err := m.Process(ctx, f)
			return err
		}, nil
	}
}

func TestSchedulerServiceScanEndToEnd(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	q := queue.New(store, queue.WithLeaseTTL(2*time.Second))

	execs := map[string]model.Executor{
		"port_scan": exec.Port(&capabilitytest.FakePortScanner{Results: []capability.PortResult{
			{IP: "203.0.113.1", Port: 443, Proto: "tcp", TLS: true},
		}}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"service_fingerprint": exec.Fingerprint(&capabilitytest.FakeServiceFingerprinter{Results: []capability.FingerprintResult{
			{IP: "203.0.113.1", Port: 443, Protocol: "ssh", Transport: "tcp", Version: "OpenSSH_8.4", Banner: "SSH-2.0-OpenSSH_8.4"},
		}}, exec.FingerprintQuery(policy.ExecutionPolicy{})),
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{Results: []capability.ProbeResult{
			{URL: "https://203.0.113.1", HostIP: "203.0.113.1", Port: "443", Scheme: "https", StatusCode: 200, Technologies: []string{"nginx"}},
		}}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
		"tls_inspect": exec.TLS(&capabilitytest.FakeTLSInspector{Results: []capability.TLSResult{
			{Host: "203.0.113.1", Port: "443", FingerprintSHA256: strings.Repeat("a", 64), SANs: []string{"a.example.com"}},
		}}, exec.TLSQuery(policy.ExecutionPolicy{}, policy.TLSOptions{})),
	}

	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 15 * time.Millisecond}, nil).WithCancels(reg)
	pool := worker.New(q, execs, mergerEmit(store), worker.Config{
		Owner: "w", PollInterval: 10 * time.Millisecond, LeaseTTL: 2 * time.Second,
	}, nil).WithCancels(reg)

	ctx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	go func() { _ = sch.Run(ctx) }()
	go func() { _ = pool.Run(ctx) }()

	plan := persistPlan(t, store, "service_scan", []string{"203.0.113.0/30"})

	var sc *model.Scan
	require.Eventually(t, func() bool {
		s, err := store.GetScan(context.Background(), plan.Scan.ID)
		if err != nil {
			return false
		}
		sc = s
		return s.Status.Terminal()
	}, 8*time.Second, 20*time.Millisecond)

	require.Equal(t, model.ScanCompleted, sc.Status)
	stages, err := store.ListStages(context.Background(), plan.Scan.ID)
	require.NoError(t, err)
	require.Len(t, stages, 5)
	for _, st := range stages {
		require.Equal(t, model.StageDone, st.Status, "stage %s", st.Name)
		if st.Name == "brute" {
			// The optional brute phase is part of service_scan. With no brute
			// executor in this test it settles without producing jobs.
			require.Zero(t, st.TotalJobs)
			continue
		}
		require.GreaterOrEqual(t, st.TotalJobs, 1, "stage %s has jobs", st.Name)
	}

	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	kinds := map[asset.Type]bool{}
	for _, a := range assets {
		kinds[a.Type] = true
		if a.Type == asset.TypeService && a.Value == "203.0.113.1/443/ssh" {
			require.Equal(t, "OpenSSH_8.4", a.Attrs["version"], "fingerprint attrs land on the asset")
		}
	}
	require.True(t, kinds[asset.TypePort], "port asset")
	require.True(t, kinds[asset.TypeService], "service asset (fingerprint)")
	require.True(t, kinds[asset.TypeURL], "url asset")
	require.True(t, kinds[asset.TypeWebApp], "webapp asset")
	require.True(t, kinds[asset.TypeCertificate], "certificate asset")

	events, err := store.ListEvents(context.Background(), plan.Scan.ID, 0, 100)
	require.NoError(t, err)
	require.NotEmpty(t, events)
}

func TestSchedulerPauseResumeAndCancel(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	slow := &slowExec{capability: "port_scan", block: block}

	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	q := queue.New(store, queue.WithLeaseTTL(2*time.Second))
	emit := func(_ context.Context, job *model.Job) (model.EmitFunc, error) {
		return func(ctx context.Context, f asset.Finding) error { return nil }, nil
	}
	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 10 * time.Millisecond}, nil).WithCancels(reg)
	pool := worker.New(q, map[string]model.Executor{"port_scan": slow}, emit, worker.Config{
		Owner: "w", PollInterval: 10 * time.Millisecond, LeaseTTL: 2 * time.Second,
	}, nil).WithCancels(reg)

	ctx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	go func() { _ = sch.Run(ctx) }()
	go func() { _ = pool.Run(ctx) }()

	plan := persistPlan(t, store, "port_scan", []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"})

	require.Eventually(t, func() bool {
		c, _ := store.CountJobStatusByScan(context.Background(), plan.Scan.ID)
		return c.Leased+c.Running > 0
	}, 5*time.Second, 10*time.Millisecond)

	// Pause (graceful): interrupts the in-flight job and pauses the scan.
	require.NoError(t, sch.Pause(context.Background(), plan.Scan.ID, scheduler.PauseGraceful))
	require.Eventually(t, func() bool {
		s, _ := store.GetScan(context.Background(), plan.Scan.ID)
		return s != nil && s.Status == model.ScanPaused
	}, 5*time.Second, 10*time.Millisecond)

	time.Sleep(100 * time.Millisecond)
	c, err := store.CountJobStatusByScan(context.Background(), plan.Scan.ID)
	require.NoError(t, err)
	require.Zero(t, c.Leased+c.Running, "paused scan must not lease jobs")

	// Resume, then cancel.
	require.NoError(t, sch.Resume(context.Background(), plan.Scan.ID))
	require.Eventually(t, func() bool {
		s, _ := store.GetScan(context.Background(), plan.Scan.ID)
		return s != nil && s.Status == model.ScanRunning
	}, 5*time.Second, 10*time.Millisecond)

	require.NoError(t, sch.Cancel(context.Background(), plan.Scan.ID))
	require.Eventually(t, func() bool {
		s, _ := store.GetScan(context.Background(), plan.Scan.ID)
		return s != nil && s.Status == model.ScanCancelled
	}, 5*time.Second, 10*time.Millisecond)
}

type slowExec struct {
	capability string
	block      chan struct{}
}

func (s *slowExec) Capability() string { return s.capability }

func (s *slowExec) Execute(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.block:
		return nil
	}
}
