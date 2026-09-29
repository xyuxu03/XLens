package scheduler_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

// fakeCrawler is a no-op WebCrawler for pipeline wiring.
type fakeCrawler struct{}

func (fakeCrawler) Crawl(ctx context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	return ctx.Err()
}

// apiExtractExec is a placeholder executor for the M6 api_extract capability.
type apiExtractExec struct{}

func (apiExtractExec) Capability() string { return "api_extract" }
func (apiExtractExec) Execute(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
	return ctx.Err()
}

// TestSchedulerFeedbackLoop drives full_recon end to end (mem store) and
// asserts the SAN feedback round: the tls stage's certificate SAN re-opens
// the resolve stage (Round 0 → 1), the new name is re-resolved, feedback
// budget is accounted, findings are backfilled to the stage, and the scan
// still settles to completed.
func TestSchedulerFeedbackLoop(t *testing.T) {
	store := mem.New()
	q := queue.New(store, queue.WithLeaseTTL(2*time.Second))

	resolver := &capability.FakeResolver{Results: map[string]capability.ResolveResult{
		"www.example.com":       {IPs: []string{"203.0.113.10"}},
		"san-extra.example.com": {IPs: []string{"203.0.113.99"}},
	}}
	execs := map[string]model.Executor{
		"subdomain": exec.Subdomain(&capability.FakeSubdomainEnumerator{
			Results: []capability.Subdomain{{Host: "www.example.com", Source: "fake"}},
		}, exec.SubdomainQuery(policy.ExecutionPolicy{}, policy.SubdomainOptions{})).WithOutputs(store),
		"resolve": exec.Resolve(resolver, exec.ResolveQuery(policy.ExecutionPolicy{}, policy.DNSOptions{})).
			WithOutputs(store),
		"port_scan": exec.Port(&capability.FakePortScanner{Results: []capability.PortResult{
			{IP: "203.0.113.10", Port: 443, Proto: "tcp", TLS: true},
		}}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"service_fingerprint": exec.Fingerprint(&capability.FakeServiceFingerprinter{Results: []capability.FingerprintResult{
			{IP: "203.0.113.10", Port: 443, Protocol: "ssh", Transport: "tcp"},
		}}, exec.FingerprintQuery(policy.ExecutionPolicy{})),
		"http_probe": exec.HTTP(&capability.FakeHTTPProber{Results: []capability.ProbeResult{
			{URL: "https://203.0.113.10", Host: "203.0.113.10", HostIP: "203.0.113.10", Port: "443", Scheme: "https", StatusCode: 200},
		}}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
		"tls_inspect": exec.TLS(&capability.FakeTLSInspector{Results: []capability.TLSResult{
			{Host: "203.0.113.10", Port: "443", FingerprintSHA256: strings.Repeat("b", 64),
				SANs: []string{"san-extra.example.com"}},
		}}, exec.TLSQuery(policy.ExecutionPolicy{}, policy.TLSOptions{})).WithOutputs(store),
		"crawl": exec.Crawl(fakeCrawler{}, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})),
		// traffic_capture without the enable flag is inert (批次 B): the
		// full_recon stage must settle without any capture machinery.
		"traffic_capture": exec.TrafficCapture(fakeCrawler{}, nil, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})),
		"api_extract":     apiExtractExec{},
	}

	findings := count.NewStageFindings()
	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 15 * time.Millisecond}, nil).
		WithCancels(reg).
		WithFindings(findings)
	emit := service.NewEmitFactory(store, store, findings, nil)
	pool := worker.New(q, execs, emit, worker.Config{
		Owner: "w", PollInterval: 10 * time.Millisecond, LeaseTTL: 2 * time.Second,
	}, nil).WithCancels(reg)

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _ = sch.Run(ctx) }()
	go func() { _ = pool.Run(ctx) }()

	// The real emit factory resolves the job's scan + project (scope/egress).
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: "p1", Name: "feedback-test"}))

	plan := persistPlan(t, store, "full_recon", []string{"example.com"})

	var sc *model.Scan
	require.Eventually(t, func() bool {
		s, err := store.GetScan(context.Background(), plan.Scan.ID)
		if err != nil {
			return false
		}
		sc = s
		return s.Status.Terminal()
	}, 10*time.Second, 20*time.Millisecond)
	if sc.Status != model.ScanCompleted {
		stgs, _ := store.ListStages(context.Background(), plan.Scan.ID)
		for _, st := range stgs {
			t.Logf("STAGE %s status=%s round=%d err=%q", st.Name, st.Status, st.Round, st.Error)
		}
	}
	require.Equal(t, model.ScanCompleted, sc.Status)
	require.Greater(t, sc.Progress.Findings, 0, "scan findings must be backfilled")

	stages, err := store.ListStages(context.Background(), plan.Scan.ID)
	require.NoError(t, err)
	require.Len(t, stages, 9)
	byName := map[string]*model.Stage{}
	for _, st := range stages {
		byName[st.Name] = st
	}

	// The SAN feedback round ran exactly once.
	resolve := byName["resolve"]
	require.Equal(t, model.StageDone, resolve.Status)
	require.Equal(t, 1, resolve.Round, "resolve stage feedback round")
	require.GreaterOrEqual(t, resolve.BudgetUsed, 1, "feedback budget accounted")
	require.Greater(t, resolve.Findings, 0, "resolve findings backfilled from counter")

	// The re-resolved SAN name landed as assets.
	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	values := map[asset.Type]map[string]bool{}
	for _, a := range assets {
		if values[a.Type] == nil {
			values[a.Type] = map[string]bool{}
		}
		values[a.Type][a.Value] = true
	}
	require.True(t, values[asset.TypeSubdomain]["san-extra.example.com"], "SAN subdomain resolved in feedback round")
	require.True(t, values[asset.TypeIP]["203.0.113.99"], "SAN subdomain IP ingested")
	require.True(t, values[asset.TypeCertificate][""+strings.Repeat("b", 64)], "certificate asset")

	// A stage_feedback event was recorded.
	events, err := store.ListEvents(context.Background(), plan.Scan.ID, 0, 200)
	require.NoError(t, err)
	sawFeedback := false
	for _, ev := range events {
		if ev.Type == scheduler.EvStageFeedback {
			sawFeedback = true
		}
	}
	require.True(t, sawFeedback, "stage_feedback event")
}
