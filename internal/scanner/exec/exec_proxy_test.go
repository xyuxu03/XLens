package exec_test

import (
	"context"
	"encoding/json"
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

// The executor must read the outbound proxy from the job's policy snapshot
// and stamp it onto the capability query (ADR 0008).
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
	require.Equal(t, "socks5://127.0.0.1:1080", prober.q.Proxy, "proxy must flow from job policy to the query")
}

func TestProxyAbsentWithoutPolicy(t *testing.T) {
	ctx := context.Background()
	inputs, err := json.Marshal([]model.ProbeTarget{{URL: "http://example.com"}})
	require.NoError(t, err)
	job := &model.Job{Capability: "http_probe", InputKind: "probe_targets", Inputs: inputs}

	prober := &captureProber{}
	e := exec.HTTP(prober, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{}))
	require.NoError(t, e.Execute(ctx, job, func(context.Context, asset.Finding) error { return nil }))
	require.Empty(t, prober.q.Proxy)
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
	require.Equal(t, "http://proxy.local:3128", crawler.q.Proxy)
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

// The guard drops denied targets and the job becomes a no-op (audit P0-2):
// a private-IP port job under the default egress never reaches the scanner.
func TestGuardBlocksPrivateTargets(t *testing.T) {
	ctx := context.Background()
	inputs, err := json.Marshal([]model.PortTarget{{Host: "10.0.0.7"}, {Host: "203.0.113.5"}})
	require.NoError(t, err)
	job := &model.Job{
		Capability: "port_scan",
		InputKind:  "port_targets",
		Inputs:     inputs,
		Policy:     json.RawMessage(`{}`), // no enforcement payload → safe default egress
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

// All targets denied → no engine call at all.
func TestGuardBlocksAllTargets(t *testing.T) {
	ctx := context.Background()
	inputs, err := json.Marshal([]model.PortTarget{{Host: "10.0.0.7"}})
	require.NoError(t, err)
	job := &model.Job{Capability: "port_scan", InputKind: "port_targets", Inputs: inputs, Policy: json.RawMessage(`{}`)}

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
