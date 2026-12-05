package scheduler_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/capability/capabilitytest"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/discovery"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/target"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// Regression: PageSize limits one database read, not the whole stage input.
// The old scheduler consumed only the first page of brute output and then
// marked resolve done, orphaning every later candidate.
func TestSchedulerDrainsEveryUpstreamOutputPage(t *testing.T) {
	// Three source pages are enough to prove the scheduler drains beyond the
	// first page without making the race-enabled full suite unnecessarily slow.
	const candidateCount = 2500
	candidates := make([]string, 0, candidateCount)
	for i := 0; i < candidateCount; i++ {
		candidates = append(candidates, fmt.Sprintf("host%04d.example.com", i))
	}
	lastName := candidates[len(candidates)-1]

	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	q := queue.New(store, queue.WithLeaseTTL(2*time.Second))
	execs := map[string]model.Executor{
		"subdomain": exec.Subdomain(&capabilitytest.FakeSubdomainEnumerator{}, exec.SubdomainQuery(policy.ExecutionPolicy{}, policy.SubdomainOptions{})).WithOutputs(store),
		"generate":  exec.Generate(&capabilitytest.FakeGenerator{Candidates: candidates}, capability.GeneratorQuery{}).WithOutputs(store),
		"resolve": exec.Resolve(&capabilitytest.FakeResolver{Results: map[string]capability.ResolveResult{
			lastName: {IPs: []string{"203.0.113.99"}},
		}}, exec.ResolveQuery(policy.ExecutionPolicy{}, policy.DNSOptions{})).WithOutputs(store),
		"http_probe":  exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
		"tls_inspect": exec.TLS(&capabilitytest.FakeTLSInspector{}, exec.TLSQuery(policy.ExecutionPolicy{}, policy.TLSOptions{})).WithOutputs(store),
		"api_extract": noopExecutor{"api_extract"},
	}
	caps := make(map[string]struct{}, len(execs))
	for name := range execs {
		caps[name] = struct{}{}
	}

	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 10 * time.Millisecond, PageSize: 1000}, nil).
		WithCancels(reg).
		WithCapabilities(caps)
	pool := worker.New(q, execs, mergerEmit(store), worker.Config{
		Owner: "w", PollInterval: 5 * time.Millisecond, LeaseTTL: 2 * time.Second,
	}, nil).WithCancels(reg)

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _ = sch.Run(ctx) }()
	go func() { _ = pool.Run(ctx) }()

	tmpl, err := discovery.Template("web", discovery.Params{})
	require.NoError(t, err)
	targets, skipped := target.Parse([]string{"example.com"})
	require.Empty(t, skipped)
	plan, err := planner.New(mapcidr.New()).Plan(planner.Request{
		ProjectID: "p1", Name: "paged-inputs", Preset: "normal", Targets: targets, Template: &tmpl,
		Enforcement: &policy.Enforcement{Egress: &policy.EgressRules{}},
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateTargetSet(ctx, plan.TargetSet, plan.Targets))
	require.NoError(t, store.CreateScan(ctx, plan.Scan))
	for _, st := range plan.Stages {
		require.NoError(t, store.CreateStage(ctx, st))
	}

	var sc *model.Scan
	require.Eventually(t, func() bool {
		var err error
		sc, err = store.GetScan(context.Background(), plan.Scan.ID)
		return err == nil && sc.Status.Terminal()
	}, 45*time.Second, 20*time.Millisecond)
	require.Equal(t, model.ScanCompleted, sc.Status)

	stages, err := store.ListStages(context.Background(), plan.Scan.ID)
	require.NoError(t, err)
	var resolve *model.Stage
	for _, st := range stages {
		if st.Name == "resolve" {
			resolve = st
			break
		}
	}
	require.NotNil(t, resolve)
	require.Positive(t, resolve.Batch)
	// Fixed recipes also resolve the bare root itself. Target-set and brute
	// edges are batched independently, so the root contributes one extra job.
	require.Equal(t, 1+(candidateCount+resolve.Batch-1)/resolve.Batch, resolve.TotalJobs, "every candidate page is materialized into resolve jobs")

	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	values := make(map[string]bool, len(assets))
	for _, a := range assets {
		values[a.Value] = true
	}
	require.True(t, values[lastName], "a candidate beyond the first source page must be resolved")
}
