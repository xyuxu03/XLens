package exec_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// authedJob builds a job whose policy snapshot carries auth material.
func authedJob(capabilityName string, inputs json.RawMessage) *model.Job {
	return &model.Job{
		ScanID: "s1", StageID: "st-s1", Capability: capabilityName, Inputs: inputs,
		Policy: json.RawMessage(`{"auth":{"headers":{"Authorization":"Bearer tok"},"cookies":"session=abc"}}`),
	}
}

// capturingQuery fakes that record the queries the executors build.
type capturingCrawler struct{ q capability.CrawlQuery }
type capturingProber struct{ q capability.ProbeQuery }
type capturingVuln struct{ q capability.VulnScanQuery }
type capturingExtractor struct{ q capability.ExtractQuery }

func (c *capturingCrawler) Crawl(_ context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	c.q = q
	return emit(capability.CrawlResult{URL: "http://example.com/x", Method: "GET"})
}
func (c *capturingProber) Probe(_ context.Context, q capability.ProbeQuery, emit func(capability.ProbeResult) error) error {
	c.q = q
	return emit(capability.ProbeResult{URL: "http://example.com/x", StatusCode: 200})
}
func (c *capturingVuln) Scan(_ context.Context, q capability.VulnScanQuery, emit func(capability.VulnResult) error) error {
	c.q = q
	return emit(capability.VulnResult{TemplateID: "t", Name: "n", Severity: "info", Host: "example.com"})
}
func (c *capturingExtractor) Extract(_ context.Context, q capability.ExtractQuery, endpoints func(capability.ExtractCandidate) error, _ func(capability.SecretResult) error, _ func(capability.DomainResult) error, _ func(capability.JSDocumentResult) error) error {
	c.q = q
	return nil
}

// TestAuthPropagationToAllCapabilities guards 批次 A1: the project/scan auth
// material must reach every web-facing capability query — including
// api_extract (previously unauthenticated, silently 401-ing behind
// session-protected API documents).
func TestAuthPropagationToAllCapabilities(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")

	cr := &capturingCrawler{}
	require.NoError(t, exec.Crawl(cr, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})).
		WithOutputs(store).Execute(context.Background(),
		authedJob("crawl", json.RawMessage(`[{"url":"http://example.com"}]`)), mergerEmit(t, store, "crawl")))
	require.Equal(t, "session=abc", cr.q.Headers["Cookie"])
	require.Equal(t, "Bearer tok", cr.q.Headers["Authorization"])

	pr := &capturingProber{}
	require.NoError(t, exec.HTTP(pr, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).
		WithOutputs(store).Execute(context.Background(),
		authedJob("http_probe", json.RawMessage(`[{"url":"http://example.com"}]`)), mergerEmit(t, store, "http_probe")))
	require.Equal(t, "session=abc", pr.q.Headers["Cookie"])

	vl := &capturingVuln{}
	require.NoError(t, exec.VulnScan(vl, exec.VulnScanQuery(policy.ExecutionPolicy{}, policy.VulnOptions{})).
		WithOutputs(store).Execute(context.Background(),
		authedJob("vuln_scan", json.RawMessage(`[{"target":"example.com"}]`)), mergerEmit(t, store, "vuln_scan")))
	require.Equal(t, "session=abc", vl.q.Headers["Cookie"])

	// api_extract (批次 A1): crawl records feed the extractor and the auth
	// material now rides the spec/JS fetches.
	ex := &capturingExtractor{}
	require.NoError(t, exec.APIExtract(ex, exec.ExtractQuery(policy.ExecutionPolicy{}, policy.DefaultExtract())).
		WithOutputs(store).Execute(context.Background(),
		authedJob("api_extract", json.RawMessage(`[{"url":"http://example.com/docs"}]`)), mergerEmit(t, store, "api_extract")))
	require.Equal(t, "session=abc", ex.q.Headers["Cookie"])
	require.Equal(t, "Bearer tok", ex.q.Headers["Authorization"])
}

// TestCrawlJSLuiceOverlay guards the JSLuice tri-state: platform default
// off (base query), scan override on via policy.
func TestCrawlJSLuiceOverlay(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	cr := &capturingCrawler{}
	job := &model.Job{
		ScanID: "s1", StageID: "st-s1", Capability: "crawl",
		Inputs: json.RawMessage(`[{"url":"http://example.com"}]`),
		Policy: json.RawMessage(`{"capability":{"jsluice":true}}`),
	}
	require.NoError(t, exec.Crawl(cr, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})).
		WithOutputs(store).Execute(context.Background(), job, mergerEmit(t, store, "crawl")))
	require.True(t, cr.q.JSLuice)

	// Without the override the platform default (off) holds.
	cr2 := &capturingCrawler{}
	job2 := &model.Job{ScanID: "s1", StageID: "st-s1", Capability: "crawl", Inputs: json.RawMessage(`[{"url":"http://example.com"}]`)}
	require.NoError(t, exec.Crawl(cr2, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})).
		WithOutputs(store).Execute(context.Background(), job2, mergerEmit(t, store, "crawl")))
	require.False(t, cr2.q.JSLuice)
}
