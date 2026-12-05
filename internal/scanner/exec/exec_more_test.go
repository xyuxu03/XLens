package exec_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/capability/capabilitytest"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/rate"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// fakeCrawler captures the roots it was asked to crawl.
type fakeCrawler struct {
	roots   []string
	results []capability.CrawlResult
}

func (f *fakeCrawler) Crawl(ctx context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	f.roots = append(f.roots, q.Root)
	for _, r := range f.results {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func TestCrawlExecutor(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	c := &fakeCrawler{results: []capability.CrawlResult{
		{URL: "https://example.com/a", Method: "GET", Tag: "a", Source: "dom", StatusCode: 200, Technologies: []string{"nginx"}},
	}}
	e := exec.Crawl(c, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})).WithOutputs(store)
	job := &model.Job{ScanID: "s1", StageID: "st-s1", Capability: "crawl", Inputs: json.RawMessage(`[{"url":"https://example.com"}]`)}

	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, store, "crawl")))
	require.Equal(t, []string{"https://example.com"}, c.roots)

	outs, err := store.ListStageOutputs(context.Background(), "st-s1", 0, 10)
	require.NoError(t, err)
	require.Len(t, outs, 1)
	var rec model.CrawlRecord
	require.NoError(t, json.Unmarshal(outs[0].Record, &rec))
	require.Equal(t, "https://example.com/a", rec.URL)
	require.Equal(t, "GET", rec.Method)

	// Crawl findings: URL asset + webapp edge.
	urls, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeURL}})
	require.NoError(t, err)
	require.Len(t, urls, 1)
	require.Equal(t, "https://example.com/a", urls[0].Value)
}

func TestCrawlDoesNotDropCatchAllChallengeOrigin(t *testing.T) {
	exec.SetWAFProbeEnabled(true)
	t.Cleanup(func() { exec.SetWAFProbeEnabled(false) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("identical CDN challenge"))
	}))
	defer server.Close()

	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	c := &fakeCrawler{}
	jobPolicy, err := json.Marshal(map[string]any{
		"enforcement": policy.Enforcement{
			ScopeCIDRs: []string{"127.0.0.1/32"},
			Egress:     &policy.EgressRules{},
		},
	})
	require.NoError(t, err)
	job := &model.Job{
		ScanID: "s1", StageID: "st-s1", Capability: "crawl",
		Inputs: json.RawMessage(fmt.Sprintf(`[{"url":%q}]`, server.URL)), Policy: jobPolicy,
	}
	require.NoError(t, exec.Crawl(c, capability.CrawlQuery{}).Execute(context.Background(), job, mergerEmit(t, store, "crawl")))
	require.Equal(t, []string{server.URL}, c.roots, "a shared WAF signature must not erase the whole crawl origin")
}

// fakeVulnScanner captures the targets it was asked to scan.
type fakeVulnScanner struct{ targets []string }

func (f *fakeVulnScanner) Scan(ctx context.Context, q capability.VulnScanQuery, emit func(capability.VulnResult) error) error {
	f.targets = q.Targets
	return emit(capability.VulnResult{
		TemplateID: "xscript", Name: "Reflected XSS", Severity: "high",
		Host: "example.com", MatchedAt: "https://example.com/?q=1", Tags: []string{"xss"},
	})
}

func TestVulnScanExecutor(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	f := &fakeVulnScanner{}
	e := exec.VulnScan(f, exec.VulnScanQuery(policy.ExecutionPolicy{}, policy.VulnOptions{})).WithOutputs(store)
	job := &model.Job{ScanID: "s1", StageID: "st-s1", Capability: "vuln_scan", Inputs: json.RawMessage(`[{"target":"example.com"}]`)}

	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, store, "vuln_scan")))
	require.Equal(t, []string{"example.com"}, f.targets)

	vulns, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeVulnerability}})
	require.NoError(t, err)
	require.Len(t, vulns, 1)
	require.Equal(t, "xscript@example.com", vulns[0].Value)
	require.Equal(t, "high", vulns[0].Attrs["severity"])

	// Reversed has_vuln edge onto the affected URL.
	edges, _, err := store.ListAssetEdges(context.Background(), vulns[0].ID)
	require.NoError(t, err)
	require.NotEmpty(t, edges)
}

// fakeASNResolver resolves every IP to the same record.
type fakeASNResolver struct{}

func (fakeASNResolver) ResolveIP(ctx context.Context, ip string) (*capability.ASNRecord, error) {
	return &capability.ASNRecord{ASN: 64512, Org: "XLens Test", Prefixes: []string{"203.0.113.0/24"}}, nil
}

func (fakeASNResolver) ResolveASN(ctx context.Context, asn uint32) (*capability.ASNRecord, error) {
	return nil, nil
}

func TestASNExecutor(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	e := exec.ASN(fakeASNResolver{}).WithOutputs(store)
	job := &model.Job{ScanID: "s1", StageID: "st-s1", Capability: "asn_resolve", Inputs: json.RawMessage(`[{"ip":"203.0.113.1"}]`)}

	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, store, "asn_resolve")))

	asns, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeASN}})
	require.NoError(t, err)
	require.Len(t, asns, 1)
	require.Equal(t, "AS64512", asns[0].Value)

	cidrs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeCIDR}})
	require.NoError(t, err)
	require.Len(t, cidrs, 1)

	outs, err := store.ListStageOutputs(context.Background(), "st-s1", 0, 10)
	require.NoError(t, err)
	require.Len(t, outs, 1)
	var rec model.CIDRTarget
	require.NoError(t, json.Unmarshal(outs[0].Record, &rec))
	require.Equal(t, "203.0.113.0/24", rec.CIDR)
}

func TestGenerateExecutor(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	gen := &capabilitytest.FakeGenerator{Candidates: []string{"a.example.com", "b.example.com"}}
	e := exec.Generate(gen, exec.GeneratorQuery(policy.ExecutionPolicy{}, policy.BruteforceOptions{})).WithOutputs(store)
	job := &model.Job{ScanID: "s1", StageID: "st-s1", Capability: "generate", Inputs: json.RawMessage(`[{"name":"example.com"}]`)}

	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, store, "generate")))

	// Candidates are stage outputs only — no findings until resolve verifies.
	subs, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Empty(t, subs)

	outs, err := store.ListStageOutputs(context.Background(), "st-s1", 0, 10)
	require.NoError(t, err)
	require.Len(t, outs, 2)
	var rec model.SubdomainRecord
	require.NoError(t, json.Unmarshal(outs[0].Record, &rec))
	require.Equal(t, "a.example.com", rec.Host)
	require.Equal(t, "generate", rec.Source)
}

// TestExecutorRateThrottle verifies the platform rate controller paces the
// executor: the PD limiter grants a burst of ceil(rate) tokens per second,
// then paces — so dispatching more items than the global burst takes
// measurable time. (Per-host buckets are keyed per host; the global level is
// the shared ceiling.)
func TestExecutorRateThrottle(t *testing.T) {
	ctl := rate.New(rate.Config{
		Global: map[rate.Class]rate.Rate{rate.ClassQPS: {PerSecond: 4}},
	})
	defer ctl.Close()

	names := make([]model.ResolveName, 0, 6)
	for i := range 6 {
		names = append(names, model.ResolveName{Name: "host" + string(rune('a'+i)) + ".example.com"})
	}
	res := &capabilitytest.FakeResolver{Results: map[string]capability.ResolveResult{}}
	e := exec.Resolve(res, exec.ResolveQuery(policy.ExecutionPolicy{}, policy.DNSOptions{})).
		WithRate(ctl, rate.ClassQPS)

	start := time.Now()
	job := &model.Job{ScanID: "s1", StageID: "st-s1", Capability: "resolve", Inputs: mustJSON(t, names)}
	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, store0(t), "resolve")))
	elapsed := time.Since(start)
	// Burst of 4, then 2 paced at 250ms each.
	require.GreaterOrEqual(t, elapsed, 200*time.Millisecond, "throttle must pace batch dispatch past the burst")
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func store0(t *testing.T) *storage.Store {
	t.Helper()
	return storagetest.Open(t)
}
