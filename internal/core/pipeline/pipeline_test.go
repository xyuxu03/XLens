package pipeline_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/alterx"
	"github.com/xyuxu/xlens/internal/adapter/asn"
	"github.com/xyuxu/xlens/internal/adapter/dnsx"
	"github.com/xyuxu/xlens/internal/adapter/httpx"
	"github.com/xyuxu/xlens/internal/adapter/subfinder"
	"github.com/xyuxu/xlens/internal/adapter/tlsx"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/pipeline"
	"github.com/xyuxu/xlens/internal/core/task"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

const testFingerprint = "a1b2c3d4e5f60718a1b2c3d4e5f60718a1b2c3d4e5f60718a1b2c3d4e5f60718"

type fakeSubfinder struct{ results []capability.Subdomain }

func (f *fakeSubfinder) Enumerate(ctx context.Context, q capability.SubdomainQuery, emit func(capability.Subdomain) error) error {
	for _, r := range f.results {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

type fakeDnsx struct {
	ips map[string][]string
}

func (f *fakeDnsx) Resolve(ctx context.Context, q capability.ResolveQuery, emit func(capability.ResolveResult) error) error {
	for _, name := range q.Names {
		ips, ok := f.ips[name]
		if !ok {
			continue
		}
		if err := emit(capability.ResolveResult{Name: name, IPs: ips}); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeDnsx) IsWildcard(_ context.Context, _ string) (bool, error) { return false, nil }

type fakeHttpx struct{}

func (f *fakeHttpx) Probe(ctx context.Context, q capability.ProbeQuery, emit func(capability.ProbeResult) error) error {
	for _, t := range q.Targets {
		if err := emit(capability.ProbeResult{
			URL: "https://" + t + "/", Host: t, HostIP: "9.9.9.9", Scheme: "https", Port: "443",
			StatusCode: 200, Title: "t", Technologies: []string{"nginx"}, CDN: true, CDNName: "cloudflare",
		}); err != nil {
			return err
		}
	}
	return nil
}

type fakeASN struct{}

func (f *fakeASN) ResolveIP(_ context.Context, _ string) (*capability.ASNRecord, error) {
	return nil, context.DeadlineExceeded
}

func (f *fakeASN) ResolveASN(_ context.Context, _ uint32) (*capability.ASNRecord, error) {
	return nil, context.DeadlineExceeded
}

type fakeTlsx struct{}

func (f *fakeTlsx) Inspect(ctx context.Context, q capability.TLSQuery, emit func(capability.TLSResult) error) error {
	for range q.Hosts {
		if err := emit(capability.TLSResult{
			Host: "scanme.sh", Port: "443", CN: "scanme.sh",
			SANs:              []string{"scanme.sh", "secret.scanme.sh"},
			FingerprintSHA256: testFingerprint,
			NotBefore:         time.Now().Add(-24 * time.Hour),
			NotAfter:          time.Now().Add(72 * time.Hour),
			TLSVersion:        "TLS 1.3",
		}); err != nil {
			return err
		}
	}
	return nil
}

func newPipelineEnv(t *testing.T, budget int, subResults []capability.Subdomain) (*task.Engine, *mem.Store, string) {
	t.Helper()
	store := mem.New()
	log := slog.New(slog.DiscardHandler)
	ctx := context.Background()
	require.NoError(t, store.CreateProject(ctx, &asset.Project{
		ID: "p1", Name: "test",
		ScopeDomains: []string{"scanme.sh"},
		ScopeCIDRs:   []string{"1.0.0.0/8", "2.0.0.0/8", "9.0.0.0/8"},
		CreatedAt:    time.Now(),
	}))

	innerGraph := asset.NewGraph(store, log)
	submitter := &pipeline.LazySubmitter{}
	pgraph := pipeline.NewGraph(innerGraph, store, store, submitter, pipeline.Config{
		Rules:                 pipeline.PassiveRules(),
		FeedbackBudgetPerTask: budget,
	}, log)
	engine := task.New(task.Config{DefaultTimeout: 10 * time.Second}, store, pgraph, event.NewBus(), log)
	submitter.Set(engine)
	require.NoError(t, engine.Start(ctx))
	require.NoError(t, engine.Register(subfinder.NewExecutor(&fakeSubfinder{results: subResults})))
	require.NoError(t, engine.Register(dnsx.NewExecutor(&fakeDnsx{ips: map[string][]string{
		"scanme.sh":        {"1.1.1.1"},
		"www.scanme.sh":    {"1.2.3.4"},
		"secret.scanme.sh": {"2.2.2.2"},
	}})))
	require.NoError(t, engine.Register(httpx.NewExecutor(&fakeHttpx{})))
	require.NoError(t, engine.Register(tlsx.NewExecutor(&fakeTlsx{})))
	require.NoError(t, engine.Register(alterx.NewExecutor(&capability.FakeGenerator{}, &fakeDnsx{ips: map[string][]string{}})))
	require.NoError(t, engine.Register(asn.NewExecutor(&fakeASN{})))

	t.Cleanup(func() {
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = engine.Shutdown(sctx)
	})
	return engine, store, "p1"
}

func TestPassiveReconFeedbackLoop(t *testing.T) {
	engine, store, pid := newPipelineEnv(t, 200, []capability.Subdomain{
		{Host: "www.scanme.sh", Source: "crtsh"},
	})

	tsk := &task.Task{ProjectID: pid, Kind: "recipe:passive_recon"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "subfinder", Params: map[string]any{"domain": "scanme.sh"}},
		{Capability: "dnsx", Params: map[string]any{"names": []string{"scanme.sh"}}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, task.TaskCompleted, got.Status)
	require.Equal(t, 13, got.Progress.TotalJobs, "2 initial + 11 feedback jobs (含 3 个 ip->asn)")
	require.Equal(t, 13, got.Progress.DoneJobs)

	jobs, err := store.ListJobsByTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	byCap := map[string]int{}
	for _, j := range jobs {
		byCap[j.Capability]++
	}
	require.Equal(t, 1, byCap["subfinder"])
	require.Equal(t, 3, byCap["dnsx"])
	require.Equal(t, 3, byCap["httpx"])
	require.Equal(t, 3, byCap["tlsx"])
	require.Equal(t, 3, byCap["asn"])

	subs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: pid, Types: []asset.Type{asset.TypeSubdomain}})
	require.NoError(t, err)
	subValues := map[string]bool{}
	for _, s := range subs {
		subValues[s.Value] = true
	}
	require.True(t, subValues["www.scanme.sh"])
	require.True(t, subValues["scanme.sh"])
	require.True(t, subValues["secret.scanme.sh"], "SAN 反哺发现的新子域")

	urls, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: pid, Types: []asset.Type{asset.TypeURL}})
	require.NoError(t, err)
	require.Len(t, urls, 3)

	certs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: pid, Types: []asset.Type{asset.TypeCertificate}})
	require.NoError(t, err)
	require.Len(t, certs, 1)
	sans, _ := certs[0].Attrs["sans"].([]string)
	require.ElementsMatch(t, []string{"scanme.sh", "secret.scanme.sh"}, sans)

	techs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: pid, Types: []asset.Type{asset.TypeTechnology}})
	require.NoError(t, err)
	require.Len(t, techs, 1)
	require.Equal(t, "nginx", techs[0].Value)

	cdns, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: pid, Types: []asset.Type{asset.TypeCDN}})
	require.NoError(t, err)
	require.Len(t, cdns, 1)
}

func TestPassiveReconScopeBlocksOutOfDomain(t *testing.T) {
	engine, store, pid := newPipelineEnv(t, 200, []capability.Subdomain{
		{Host: "www.scanme.sh", Source: "crtsh"},
		{Host: "evil.example.com", Source: "crtsh"},
	})

	tsk := &task.Task{ProjectID: pid, Kind: "recipe:passive_recon"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "subfinder", Params: map[string]any{"domain": "scanme.sh"}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	jobs, err := store.ListJobsByTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	for _, j := range jobs {
		if j.Capability != "dnsx" && j.Capability != "httpx" {
			continue
		}
		p := j.Params
		names, _ := p["names"].([]any)
		targets, _ := p["targets"].([]any)
		for _, n := range names {
			require.NotEqual(t, "evil.example.com", n)
		}
		for _, n := range targets {
			require.NotEqual(t, "evil.example.com", n)
		}
	}
}

func TestPassiveReconBudget(t *testing.T) {
	engine, store, pid := newPipelineEnv(t, 1, []capability.Subdomain{
		{Host: "www.scanme.sh", Source: "crtsh"},
	})
	tsk := &task.Task{ProjectID: pid, Kind: "recipe:passive_recon"}
	require.NoError(t, engine.SubmitTask(context.Background(), tsk, []*task.Job{
		{Capability: "subfinder", Params: map[string]any{"domain": "scanme.sh"}},
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	require.NoError(t, engine.Wait(ctx, tsk.ID))

	got, err := store.GetTask(context.Background(), tsk.ID)
	require.NoError(t, err)
	require.Equal(t, 2, got.Progress.TotalJobs, "1 initial + at most 1 feedback job")
}
