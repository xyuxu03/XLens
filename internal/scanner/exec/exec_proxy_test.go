package exec_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// captureProber records the query it was called with.
type captureProber struct{ q capability.ProbeQuery }

func (c *captureProber) Probe(_ context.Context, q capability.ProbeQuery, emit func(capability.ProbeResult) error) error {
	c.q = q
	return emit(capability.ProbeResult{Input: "http://example.com", URL: "http://example.com"})
}

// captureCrawler records the query it was called with.
type captureCrawler struct{ q capability.CrawlQuery }

func (c *captureCrawler) Crawl(_ context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	c.q = q
	return emit(capability.CrawlResult{URL: q.Root, Method: "GET"})
}

// The executor routes the engine through the per-policy loopback guard proxy
// (audit P0-1): every hop (redirects included) is scope/egress enforced; the
// job's real proxy is chained upstream of the guard.
func TestProxyFromJobPolicySnapshot(t *testing.T) {
	ctx := context.Background()

	inputs, err := json.Marshal([]model.ProbeTarget{{URL: "http://example.com"}})
	require.NoError(t, err)
	job := &model.Job{
		Capability: "http_probe",
		InputKind:  "probe_targets",
		Inputs:     inputs,
		Policy:     json.RawMessage(`{"timeout":10000000000,"proxy_url":"socks5://127.0.0.1:1080"}`),
	}

	prober := &captureProber{}
	e := exec.HTTP(prober, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{}))
	var findings []asset.Finding
	require.NoError(t, e.Execute(ctx, job, func(_ context.Context, f asset.Finding) error {
		findings = append(findings, f)
		return nil
	}))
	require.NotEmpty(t, findings)
	requireGuardProxy(t, prober.q.Proxy)
	require.NotEqual(t, "socks5://127.0.0.1:1080", prober.q.Proxy, "engine must see the guard proxy, not the upstream")
}

// Even without a policy payload the engine goes through the guard proxy: the
// default egress (deny private/metadata) must hold on every hop.
func TestGuardProxyAlwaysApplied(t *testing.T) {
	ctx := context.Background()
	inputs, err := json.Marshal([]model.ProbeTarget{{URL: "http://example.com"}})
	require.NoError(t, err)
	job := &model.Job{Capability: "http_probe", InputKind: "probe_targets", Inputs: inputs}

	prober := &captureProber{}
	e := exec.HTTP(prober, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{}))
	require.NoError(t, e.Execute(ctx, job, func(context.Context, asset.Finding) error { return nil }))
	requireGuardProxy(t, prober.q.Proxy)
}

func TestProxyCrawlQuery(t *testing.T) {
	ctx := context.Background()
	inputs, err := json.Marshal([]model.CrawlRoot{{URL: "http://example.com"}})
	require.NoError(t, err)
	job := &model.Job{
		Capability: "crawl",
		InputKind:  "crawl_roots",
		Inputs:     inputs,
		Policy:     json.RawMessage(`{"proxy_url":"http://proxy.local:3128"}`),
	}

	crawler := &captureCrawler{}
	e := exec.Crawl(crawler, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{}))
	require.NoError(t, e.Execute(ctx, job, func(context.Context, asset.Finding) error { return nil }))
	requireGuardProxy(t, crawler.q.Proxy)
}

// requireGuardProxy asserts the engine receives the per-policy loopback guard
// proxy URL (http://127.0.0.1:<port>), not a raw upstream.
func requireGuardProxy(t *testing.T, proxy string) {
	t.Helper()
	require.True(t, strings.HasPrefix(proxy, "http://127.0.0.1:"), "engine must be pointed at the loopback guard proxy, got %q", proxy)
}

// Per-scan capability options ride the job snapshot and overlay the base
// query (audit P0-1): tech_detect must reach the adapter even though the
// executor was built with an empty base.
func TestCapabilityOptionsOverlay(t *testing.T) {
	ctx := context.Background()
	inputs, err := json.Marshal([]model.ProbeTarget{{URL: "http://example.com"}})
	require.NoError(t, err)
	job := &model.Job{
		Capability: "http_probe",
		InputKind:  "probe_targets",
		Inputs:     inputs,
		Policy:     json.RawMessage(`{"timeout":10000000000,"capability":{"tech_detect":true,"follow_redirects":true}}`),
	}

	prober := &captureProber{}
	e := exec.HTTP(prober, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{}))
	require.NoError(t, e.Execute(ctx, job, func(context.Context, asset.Finding) error { return nil }))
	require.True(t, prober.q.TechDetect, "tech_detect must flow from the snapshot to the query")
	require.True(t, prober.q.FollowRedirects)
}

// A private-IP port job under an explicit deny_private egress never reaches the
// scanner (audit P0-2).
func TestGuardBlocksPrivateTargets(t *testing.T) {
	ctx := context.Background()
	inputs, err := json.Marshal([]model.PortTarget{{Host: "10.0.0.7"}, {Host: "203.0.113.5"}})
	require.NoError(t, err)
	job := &model.Job{
		Capability: "port_scan",
		InputKind:  "port_targets",
		Inputs:     inputs,
		Policy:     json.RawMessage(`{"enforcement":{"egress":{"deny_private":true,"deny_metadata":true,"allow_cidrs":[],"deny_cidrs":[]}}}`),
	}

	calls := 0
	scanner := portScannerFunc(func(ctx context.Context, q capability.PortScanQuery, emit func(capability.PortResult) error) error {
		calls++
		require.Equal(t, []string{"203.0.113.5"}, q.Targets, "only the public target may reach the engine")
		return nil
	})
	e := exec.Port(scanner, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{}))
	require.NoError(t, e.Execute(ctx, job, func(context.Context, asset.Finding) error { return nil }))
	require.Equal(t, 1, calls)
}

// All targets denied by an explicit deny_private egress → no engine call at all.
func TestGuardBlocksAllTargets(t *testing.T) {
	ctx := context.Background()
	inputs, err := json.Marshal([]model.PortTarget{{Host: "10.0.0.7"}})
	require.NoError(t, err)
	job := &model.Job{Capability: "port_scan", InputKind: "port_targets", Inputs: inputs, Policy: json.RawMessage(`{"enforcement":{"egress":{"deny_private":true,"deny_metadata":true,"allow_cidrs":[],"deny_cidrs":[]}}}`)}

	calls := 0
	scanner := portScannerFunc(func(ctx context.Context, q capability.PortScanQuery, emit func(capability.PortResult) error) error {
		calls++
		return nil
	})
	e := exec.Port(scanner, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{}))
	require.NoError(t, e.Execute(ctx, job, func(context.Context, asset.Finding) error { return nil }))
	require.Equal(t, 0, calls)
}

type portScannerFunc func(ctx context.Context, q capability.PortScanQuery, emit func(capability.PortResult) error) error

func (f portScannerFunc) Scan(ctx context.Context, q capability.PortScanQuery, emit func(capability.PortResult) error) error {
	return f(ctx, q, emit)
}
