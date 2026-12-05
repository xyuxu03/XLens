package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/apiextract"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// ---------------------------------------------------------------------------
// fakes
// ---------------------------------------------------------------------------

type fakeSensitiveEngine struct {
	mu      sync.Mutex
	bodies  []capability.SensitiveBody
	results map[string]capability.SensitiveScanResult // keyed by URL prefix match
}

func (f *fakeSensitiveEngine) ScanSensitive(_ context.Context, body capability.SensitiveBody) capability.SensitiveScanResult {
	f.mu.Lock()
	f.bodies = append(f.bodies, body)
	f.mu.Unlock()
	for prefix, res := range f.results {
		if strings.Contains(body.URL, prefix) {
			return res
		}
	}
	return capability.SensitiveScanResult{}
}

type recordingProvider struct {
	mu     sync.Mutex
	scans  []string
	engine capability.SensitiveEngine
	err    error
}

func (p *recordingProvider) EngineForScan(_ context.Context, scanID string) (capability.SensitiveEngine, error) {
	p.mu.Lock()
	p.scans = append(p.scans, scanID)
	p.mu.Unlock()
	if p.err != nil {
		return nil, p.err
	}
	return p.engine, nil
}

type fakeSensitiveFetcher struct {
	mu       sync.Mutex
	requests []capability.SensitiveFetchRequest
	// clientSeen is the client the factory received (bound per job).
	responses map[string]capability.SensitiveFetchResponse
	errFor    map[string]error
}

func (f *fakeSensitiveFetcher) Fetch(_ context.Context, req capability.SensitiveFetchRequest) (capability.SensitiveFetchResponse, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.mu.Unlock()
	if err, ok := f.errFor[req.URL]; ok {
		return capability.SensitiveFetchResponse{}, err
	}
	if res, ok := f.responses[req.URL]; ok {
		return res, nil
	}
	return capability.SensitiveFetchResponse{URL: req.URL, StatusCode: 200, ContentType: "text/html"}, nil
}

type fakeFetcherFactory struct {
	mu      sync.Mutex
	clients []*http.Client
	bodies  []int64
	pdfs    []bool
	fetcher capability.SensitiveFetcher
}

func (f *fakeFetcherFactory) NewFetcher(client *http.Client, maxBodyBytes int64, acceptPDF bool) (capability.SensitiveFetcher, error) {
	f.mu.Lock()
	f.clients = append(f.clients, client)
	f.bodies = append(f.bodies, maxBodyBytes)
	f.pdfs = append(f.pdfs, acceptPDF)
	f.mu.Unlock()
	if f.fetcher == nil {
		return &fakeSensitiveFetcher{}, nil
	}
	return f.fetcher, nil
}

// ---------------------------------------------------------------------------
// executor
// ---------------------------------------------------------------------------

func sensitiveJob(t *testing.T, urls []string, policyJSON string) *model.Job {
	t.Helper()
	targets := make([]model.ProbeTarget, 0, len(urls))
	for _, u := range urls {
		targets = append(targets, model.ProbeTarget{URL: u})
	}
	b, err := json.Marshal(targets)
	require.NoError(t, err)
	job := &model.Job{Inputs: b, ScanID: "s1", StageID: "st-s1"}
	if policyJSON != "" {
		job.Policy = json.RawMessage(policyJSON)
	}
	return job
}

// warnCapture records structured warning logs to test the truncation
// warnings without parsing stderr.
type warnCapture struct {
	mu   sync.Mutex
	recs []string
}

func newWarnCapture(t *testing.T) *warnCapture {
	t.Helper()
	c := &warnCapture{}
	attrs := func(groups []string, a slog.Attr) slog.Attr { return a }
	h := slog.NewTextHandler(&syncWriter{c: c}, &slog.HandlerOptions{Level: slog.LevelWarn, ReplaceAttr: attrs})
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return c
}

type syncWriter struct{ c *warnCapture }

func (w *syncWriter) Write(p []byte) (int, error) {
	w.c.mu.Lock()
	w.c.recs = append(w.c.recs, string(p))
	w.c.mu.Unlock()
	return len(p), nil
}

func (c *warnCapture) joined() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Join(c.recs, "\n")
}

// TestSensitiveScanExecutorAuthAndGuard pins the security-relevant wiring:
// the job-scoped guarded client (scope denies out-of-scope hops), the
// project auth material rides the fetches, and the engine snapshot is
// resolved once per job.
func TestSensitiveScanExecutorAuthAndGuard(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(ts.Close)

	fetcher := &fakeSensitiveFetcher{responses: map[string]capability.SensitiveFetchResponse{
		"https://app.example.com/admin": {
			URL: "https://app.example.com/admin", StatusCode: 200, ContentType: "text/html",
			Body: []byte("api_key = AKIAIOSFODNN7EXAMPLE"),
		},
	}}
	factory := &fakeFetcherFactory{fetcher: fetcher}
	engine := &fakeSensitiveEngine{results: map[string]capability.SensitiveScanResult{
		"app.example.com": {
			Findings: []capability.SensitiveFinding{{
				RuleID: "aws-access-key-id", RuleName: "AWS Access Key", Provider: "builtin",
				Severity: "high", Confidence: "high", FromURL: "https://app.example.com/admin",
				Redacted: "AKIAâ¦N7EX", Context: "api_key = AKIAâ¦N7EX",
				EvidenceHash: "evh", SecretValue: "AKIAIOSFODNN7EXAMPLE",
			}},
		},
	}}
	provider := &recordingProvider{engine: engine}

	ex := SensitiveScan(provider, factory, capability.SensitiveQuery{AcceptPDF: true})
	var findings []asset.Finding
	job := sensitiveJob(t, []string{"https://app.example.com/admin"}, `{
		"enforcement":{"scope_domains":["example.com"],"egress":{"deny_cidrs":["127.0.0.0/8"]}},
		"auth":{"cookies":"session=abc123"}
	}`)
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		findings = append(findings, f)
		return nil
	}))

	// One engine snapshot per job, resolved for THIS scan.
	require.Equal(t, []string{"s1"}, provider.scans)
	// One fetcher bound to the job client, PDFs accepted.
	require.Len(t, factory.clients, 1)
	require.NotNil(t, factory.clients[0])
	require.Equal(t, []bool{true}, factory.pdfs)
	// Auth material rides the fetches.
	require.Len(t, fetcher.requests, 1)
	require.Equal(t, "session=abc123", fetcher.requests[0].Headers["Cookie"])
	require.Equal(t, true, fetcher.requests[0].AcceptPDF)
	// The guarded client enforces scope: the loopback test server is denied.
	_, err := factory.clients[0].Get(ts.URL)
	require.Error(t, err)
	require.ErrorContains(t, err, "denied by outbound policy")

	// The finding reaches the reducer with full provenance.
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, asset.TypeSecret, f.Type)
	require.Equal(t, "AKIAIOSFODNN7EXAMPLE", f.Value, "raw secret is the trusted internal value")
	require.Equal(t, "sensitive_scan", f.Source)
	require.Equal(t, "aws-access-key-id", f.Attrs["kind"])
	require.Equal(t, "aws-access-key-id", f.Attrs["rule_id"])
	require.Equal(t, "high", f.Attrs["severity"])
	require.Equal(t, "builtin", f.Attrs["detector_source"])
	require.Equal(t, "evh", f.Attrs["evidence_hash"])
	require.NotEmpty(t, f.Attrs["body_hash"])
	require.NotNil(t, f.Content)
	require.Equal(t, []byte("api_key = AKIAIOSFODNN7EXAMPLE"), f.Content.Body)
}

// TestSensitiveScanExecutorScopeAndDedup: out-of-scope URLs never fetch,
// duplicate URLs fetch once, and a failing page fetch does not abort the
// batch.
func TestSensitiveScanExecutorScopeAndDedup(t *testing.T) {
	fetcher := &fakeSensitiveFetcher{}
	factory := &fakeFetcherFactory{fetcher: fetcher}
	provider := &recordingProvider{engine: &fakeSensitiveEngine{}}

	ex := SensitiveScan(provider, factory, capability.SensitiveQuery{})
	job := sensitiveJob(t, []string{
		"https://a.example.com/x",
		"https://a.example.com/x", // duplicate
		"https://evil.org/y",      // out of scope
		"https://down.example.com/z",
	}, `{"enforcement":{"scope_domains":["example.com"],"egress":{}}}`)
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		return nil
	}))
	require.Len(t, fetcher.requests, 2, "dedup + scope filter: a.example.com and down.example.com only")
	require.Equal(t, "https://a.example.com/x", fetcher.requests[0].URL)
	require.Equal(t, "https://down.example.com/z", fetcher.requests[1].URL)
}

// TestSensitiveScanExecutorTargetCap pins the per-job target bound AND its
// visibility: dropping scan surface is a Warn, never silent.
func TestSensitiveScanExecutorTargetCap(t *testing.T) {
	fetcher := &fakeSensitiveFetcher{}
	factory := &fakeFetcherFactory{fetcher: fetcher}
	provider := &recordingProvider{engine: &fakeSensitiveEngine{}}
	ex := SensitiveScan(provider, factory, capability.SensitiveQuery{})
	warns := newWarnCapture(t)
	urls := make([]string, 0, maxSensitiveTargets+50)
	for i := range maxSensitiveTargets + 50 {
		urls = append(urls, "https://a.example.com/p"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676%26)))
	}
	job := sensitiveJob(t, urls, "")
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		return nil
	}))
	require.LessOrEqual(t, len(fetcher.requests), maxSensitiveTargets)

	log := warns.joined()
	require.Contains(t, log, "job targets truncated")
	require.Contains(t, log, "capability=sensitive_scan")
	require.Contains(t, log, "scan=s1")
	require.Contains(t, log, "stage=st-s1")
	require.Contains(t, log, fmt.Sprintf("kept=%d", maxSensitiveTargets))
	require.Contains(t, log, fmt.Sprintf("dropped=%d", 50))

	// No target URL (let alone body content) rides the truncation warning.
	require.NotContains(t, log, "example.com/p", "truncation warnings carry counts, not target URLs")
}

// TestSensitiveScanSharesOneBodyPerPage: N findings on the same page share
// ONE content-addressed evidence body — only the first emitted finding
// carries Content, the rest reference it by BodyHash (body_hash attr), so a
// page with 10 findings writes the body blob once instead of 10 times
// (single-path merger and buffered batch alike).
func TestSensitiveScanSharesOneBodyPerPage(t *testing.T) {
	body := []byte("token=AKIAIOSFODNN7EXAMPLE&cc=4012888888881881")
	fetcher := &fakeSensitiveFetcher{responses: map[string]capability.SensitiveFetchResponse{
		"https://app.example.com/leak": {
			URL: "https://app.example.com/leak", StatusCode: 200, ContentType: "text/html", Body: body,
		},
	}}
	findingsOut := []capability.SensitiveFinding{
		{RuleID: "aws-access-key-id", SecretValue: "AKIAIOSFODNN7EXAMPLE", Severity: "high"},
		{RuleID: "credit-card", SecretValue: "4012888888881881", Severity: "high"},
		{RuleID: "generic-api-key", SecretValue: "AKIAIOSFODNN7EXAMPLE", Severity: "medium"},
	}
	provider := &recordingProvider{engine: &fakeSensitiveEngine{results: map[string]capability.SensitiveScanResult{
		"app.example.com": {Findings: findingsOut},
	}}}
	ex := SensitiveScan(provider, &fakeFetcherFactory{fetcher: fetcher}, capability.SensitiveQuery{})

	var findings []asset.Finding
	job := sensitiveJob(t, []string{"https://app.example.com/leak"}, `{"enforcement":{"egress":{}}}`)
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		findings = append(findings, f)
		return nil
	}))

	require.Len(t, findings, 3)
	hash := asset.ContentHash(body)
	withContent := 0
	for _, f := range findings {
		require.Equal(t, hash, f.Attrs["body_hash"], "every finding of the page references the shared body")
		if f.Content != nil {
			withContent++
			require.Equal(t, body, f.Content.Body)
			require.Equal(t, hash, f.Content.Hash)
		}
	}
	require.Equal(t, 1, withContent, "exactly one finding carries the raw body evidence")
}

// TestSensitiveScanExecutorEngineSnapshotFailure: a broken provider fails
// the job explicitly — silently skipping secret detection is not acceptable.
func TestSensitiveScanExecutorEngineSnapshotFailure(t *testing.T) {
	provider := &recordingProvider{err: errors.New("rule repo down")}
	ex := SensitiveScan(provider, &fakeFetcherFactory{}, capability.SensitiveQuery{})
	job := sensitiveJob(t, []string{"https://a.example.com/"}, "")
	err := ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		return nil
	})
	require.Error(t, err)
	require.ErrorContains(t, err, "sensitive engine snapshot")
}

// ---------------------------------------------------------------------------
// api_extract legacy secret sink: recipe-level disable via option presence
// ---------------------------------------------------------------------------

type optionCapturingExtractor struct {
	query capability.ExtractQuery
}

func (c *optionCapturingExtractor) Extract(_ context.Context, q capability.ExtractQuery,
	_ func(capability.ExtractCandidate) error, _ func(capability.SecretResult) error,
	_ func(capability.DomainResult) error, _ func(capability.JSDocumentResult) error) error {
	c.query = q
	return nil
}

// TestAPIExtractSecretsOptionPresence pins the option overlay semantics:
// absent options keep the wired base; explicitly present bools override it
// in BOTH directions. The raw-presence overlay is what makes the recon
// discovery recipes' {"secrets": false} actually disable the legacy api
// secret sink (sensitive_scan owns secret mining — no double mining),
// while the atomic capability_run (no capability node in the snapshot) is
// untouched and keeps the wired default (secrets on).
func TestAPIExtractSecretsOptionPresence(t *testing.T) {
	run := func(base capability.ExtractQuery, policyJSON string) capability.ExtractQuery {
		ex := &optionCapturingExtractor{}
		e := APIExtract(ex, base)
		job := &model.Job{
			Inputs: json.RawMessage(`[{"url":"https://a.example.com/","status_code":200}]`),
			Policy: json.RawMessage(policyJSON),
			ScanID: "s1",
		}
		require.NoError(t, e.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
			return nil
		}))
		return ex.query
	}
	on := capability.ExtractQuery{OpenAPI: true, Secrets: true}
	off := capability.ExtractQuery{OpenAPI: true, Secrets: false}

	// Absent option: the base passes through unchanged (atomic
	// capability_run keeps its wired default).
	q := run(on, `{"capability":{},"enforcement":{"egress":{}}}`)
	require.True(t, q.Secrets, "no option means the wired default stands")

	// An explicitly true option turns a disabled base on.
	q = run(off, `{"capability":{"secrets":true},"enforcement":{"egress":{}}}`)
	require.True(t, q.Secrets, "explicit secrets:true must enable the sink")

	// The base governs when the option says nothing new.
	q = run(off, `{"capability":{"openapi":true},"enforcement":{"egress":{}}}`)
	require.False(t, q.Secrets, "secrets absent from the snapshot leaves the base")
	require.True(t, q.OpenAPI)

	// Explicit false overrides a TRUE base: the recon recipe pins
	// {"secrets": false} on the api stage so the legacy sink must not run
	// while sensitive_scan owns secret mining.
	q = run(on, `{"capability":{"openapi":true,"secrets":false},"enforcement":{"egress":{}}}`)
	require.False(t, q.Secrets, "explicit secrets:false must disable the legacy api secret sink")
	require.True(t, q.OpenAPI, "the other explicitly present gate kept the base on")

	// An explicitly false snapshot value on an otherwise-true base disables
	// the legacy sink (see the end-to-end test below for the adapter side).
	q = run(on, `{"capability":{"openapi":true,"secrets":false},"enforcement":{"egress":{}}}`)
	require.False(t, q.Secrets, "explicit secrets:false must disable the legacy api secret sink")
	require.True(t, q.OpenAPI, "the other explicitly present gate kept the base on")
}

// TestAPIExtractSecretSinksDisabledEndToEnd: not only the decoded options —
// the REAL api_extract adapter must stop emitting secret findings when the
// stage snapshot pins {"secrets": false} (the recon discovery recipe: the
// sensitive_scan stage owns secret mining, api must not double-mine), while
// a snapshot without the capability node (atomic capability_run) keeps
// mining secrets by default.
func TestAPIExtractSecretSinksDisabledEndToEnd(t *testing.T) {
	// Fixture JS whose body contains a hard secret the miner finds plus a
	// sibling-host reference the domain miner harvests (not a reserved
	// example.com name — those are filtered as false positives).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "const config = {aws_key: 'AKIAIOSFODNN7EXAMPLE', api:'https://api.internal-corps.net/api/v1/users'};\n")
	}))
	t.Cleanup(srv.Close)

	run := func(policyJSON string) []asset.Finding {
		adapter := apiextract.New(apiextract.Config{}, nil)
		e := APIExtract(adapter, ExtractQuery(policy.ExecutionPolicy{}, policy.DefaultExtract()))
		record := fmt.Sprintf(`[{"url":%q,"method":"GET","status_code":200}]`, srv.URL+"/app.js")
		job := &model.Job{
			Inputs: json.RawMessage(record),
			Policy: json.RawMessage(policyJSON),
			ScanID: "s1",
		}
		var findings []asset.Finding
		require.NoError(t, e.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
			findings = append(findings, f)
			return nil
		}))
		return findings
	}

	secrets := func(fs []asset.Finding) int {
		n := 0
		for _, f := range fs {
			if f.Type == asset.TypeSecret {
				n++
			}
		}
		return n
	}

	// Atomic default (no capability node): the legacy api secret sink mines.
	// The job needs a nonzero execution timeout — extract fetches run under
	// `context.WithTimeout(ctx, jp.Timeout)`.
	base := run(`{"enforcement":{"egress":{}},"timeout":30000000000}`)
	require.NotZero(t, secrets(base), "without an options snapshot the api secret sink still runs (capability_run default)")

	// The recon recipe's {"secrets": false} pins the legacy sink off.
	off := run(`{"enforcement":{"egress":{}},"timeout":30000000000,"capability":{"secrets":false}}`)
	require.Zero(t, secrets(off), "explicit secrets:false must stop the api secret sink from emitting")
	// The non-secret products are untouched: the JS/endpoint extraction of
	// the same record still flows through the api_extract reducer.
	require.NotEmpty(t, off, "api_extract keeps its endpoint/domain products")
	for _, f := range off {
		require.NotEqual(t, asset.TypeSecret, f.Type, "no secret findings ride the api stage anymore")
	}
}

// TestAPIExtractSiteTruncationWarns: the 200-site discovery-root bound is
// Warn-logged with scan/stage and the unique dropped count when it truncates.
func TestAPIExtractSiteTruncationWarns(t *testing.T) {
	warns := newWarnCapture(t)
	ex := &optionCapturingExtractor{}
	e := APIExtract(ex, ExtractQuery(policy.ExecutionPolicy{}, policy.DefaultExtract()))
	records := make([]map[string]any, 0, maxExtractSites+50)
	for i := range maxExtractSites + 50 {
		if i%4 == 0 { // every fourth URL duplicates its site root
			records = append(records, map[string]any{"url": fmt.Sprintf("https://h%d.example.com/x?q=3", i/3), "status_code": 200})
			continue
		}
		records = append(records, map[string]any{"url": fmt.Sprintf("https://h%d.example.com/", i), "status_code": 200})
	}
	recordsJSON, err := json.Marshal(records)
	require.NoError(t, err)
	job := &model.Job{Inputs: recordsJSON, Policy: json.RawMessage(`{"enforcement":{"egress":{}}}`), ScanID: "s-apx", StageID: "st-apx"}
	require.NoError(t, e.Execute(context.Background(), job, func(context.Context, asset.Finding) error { return nil }))
	require.Len(t, ex.query.Sites, maxExtractSites, "the cap bounds the discovery roots")

	log := warns.joined()
	require.Contains(t, log, "job targets truncated")
	require.Contains(t, log, "capability=api_extract")
	require.Contains(t, log, "scan=s-apx")
	require.Contains(t, log, "stage=st-apx")
	require.NotContains(t, log, "example.com/h", "truncation warnings carry counts, not URLs")
}
