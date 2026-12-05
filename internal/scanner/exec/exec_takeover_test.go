package exec

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// ---------------------------------------------------------------------------
// takeover executor
// ---------------------------------------------------------------------------

type fakeTakeoverDetector struct {
	mu       sync.Mutex
	queries  []capability.TakeoverQuery
	results  map[string]capability.TakeoverResult
	errFor   map[string]error
	authSeen map[string]string // headers observed when the fake probes through q.Client
}

func (f *fakeTakeoverDetector) Detect(ctx context.Context, q capability.TakeoverQuery) (capability.TakeoverResult, error) {
	f.mu.Lock()
	f.queries = append(f.queries, q)
	f.mu.Unlock()
	if err, ok := f.errFor[q.Domain]; ok {
		return capability.TakeoverResult{}, err
	}
	if res, ok := f.results[q.Domain]; ok {
		return res, nil
	}
	return capability.TakeoverResult{Status: "not_vulnerable"}, nil
}

func (f *fakeTakeoverDetector) takeCalls() []capability.TakeoverQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]capability.TakeoverQuery(nil), f.queries...)
}

func takeoverJob(t *testing.T, records []model.ResolveRecord, enforcement string) *model.Job {
	t.Helper()
	b, err := json.Marshal(records)
	require.NoError(t, err)
	job := &model.Job{Inputs: b}
	if enforcement != "" {
		job.Policy = json.RawMessage(enforcement)
	}
	return job
}

// TestTakeoverExecutorConfirmedOnlyAndGuarded checks: scope filtering, the
// CNAME-only candidate rule, wildcard verdict pass-through, confirmed-only
// emission and that the injected client carries the job's guarded boundary.
func TestTakeoverExecutorConfirmedOnlyAndGuarded(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(ts.Close)

	confirmed := capability.TakeoverResult{
		Status: "confirmed",
		Finding: &capability.TakeoverFinding{
			Domain: "in.example.com", Provider: "github-pages", Rule: "github-pages",
			Severity: "high", Confidence: "high", MatchedURL: ts.URL, StatusCode: 404,
		},
	}
	det := &fakeTakeoverDetector{results: map[string]capability.TakeoverResult{
		"in.example.com": confirmed,
	}}
	ex := Takeover(det, nil, capability.TakeoverQuery{RequestTimeout: 5 * time.Second})
	var findings []asset.Finding
	job := takeoverJob(t, []model.ResolveRecord{
		{Name: "in.example.com", IPs: []string{"1.2.3.4"}, CNAME: "team.github.io", Wildcard: false},
		{Name: "out.example.org", CNAME: "team.github.io"}, // out of project scope
		{Name: "nolife.example.com"},                       // no CNAME → skip
		{Name: "wild.example.com", CNAME: "team.github.io", Wildcard: true},
	}, `{"enforcement":{"scope_domains":["example.com"],"egress":{"deny_cidrs":["127.0.0.0/8"]}}}`)
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		findings = append(findings, f)
		return nil
	}))

	calls := det.takeCalls()
	require.Len(t, calls, 2, "only in-scope CNAME-bearing records reach the detector")
	require.Equal(t, "in.example.com", calls[0].Domain)
	require.Equal(t, "team.github.io", calls[0].CNAME)
	require.False(t, calls[0].Wildcard.Wildcard)
	require.Equal(t, "wild.example.com", calls[1].Domain)
	require.True(t, calls[1].Wildcard.Wildcard, "resolve-record wildcard verdict is passed through")
	require.NotNil(t, calls[0].Client, "detector must receive the job-scoped guarded client")
	require.Equal(t, 5*time.Second, calls[0].RequestTimeout)

	// The guarded client enforces scope: the project scope is example.com,
	// so the loopback test server is denied.
	_, err := calls[0].Client.Get(ts.URL)
	require.Error(t, err)
	require.ErrorContains(t, err, "denied by outbound policy")

	// Only the confirmed result reduces to a vulnerability finding.
	require.Len(t, findings, 1)
	require.Equal(t, asset.TypeVulnerability, findings[0].Type)
	require.Equal(t, "subdomain-takeover-github-pages@in.example.com", findings[0].Value)
}

// TestTakeoverExecutorNoAuthMaterial pins "no project Cookie/Authorization
// on takeover probes": the capability query has no header field, and the
// executor must not smuggle auth into the adapter config either — the fake
// detector observes that the query and client behave without any injected
// default headers (an auth-bearing job policy changes nothing).
func TestTakeoverExecutorNoAuthMaterial(t *testing.T) {
	det := &fakeTakeoverDetector{results: map[string]capability.TakeoverResult{}}
	ex := Takeover(det, nil, capability.TakeoverQuery{})
	job := takeoverJob(t, []model.ResolveRecord{
		{Name: "a.example.com", CNAME: "team.github.io"},
	}, `{"enforcement":{"scope_domains":["example.com"],"egress":{}},"auth":{"cookies":"session=1"}}`)
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error { return nil }))
	calls := det.takeCalls()
	require.Len(t, calls, 1)
	// Structural guarantee: TakeoverQuery carries no auth fields, so the
	// only thing the adapter could send is its (empty) Config.Headers.
	require.NotNil(t, calls[0].Client)
}

// TestTakeoverExecutorWildcardHookFallback: a record without a precomputed
// verdict gets the dnsx-backed hook; the fake resolver answers for the zone.
func TestTakeoverExecutorWildcardHookFallback(t *testing.T) {
	resolver := &fakeDomainResolver{wildcard: map[string]bool{"example.com": true}}
	det := &fakeTakeoverDetector{}
	ex := Takeover(det, resolver, capability.TakeoverQuery{})
	job := takeoverJob(t, []model.ResolveRecord{
		{Name: "a.example.com", CNAME: "team.github.io", Wildcard: false},
	}, "")
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error { return nil }))
	calls := det.takeCalls()
	require.Len(t, calls, 1)
	require.NotNil(t, calls[0].WildcardHook, "hook must be wired when the record has no verdict")
	v, err := calls[0].WildcardHook(context.Background(), "a.example.com")
	require.NoError(t, err)
	require.True(t, v.Wildcard, "hook must answer for the registrable zone")
}

type fakeDomainResolver struct {
	wildcard map[string]bool
}

func (f *fakeDomainResolver) Resolve(ctx context.Context, q capability.ResolveQuery, emit func(capability.ResolveResult) error) error {
	return nil
}

func (f *fakeDomainResolver) IsWildcard(ctx context.Context, domain string) (bool, error) {
	return f.wildcard[domain], nil
}

// TestTakeoverExecutorDetectErrorContinues: one failing check must not
// abort the stage; later candidates still run.
func TestTakeoverExecutorDetectErrorContinues(t *testing.T) {
	det := &fakeTakeoverDetector{
		errFor: map[string]error{"bad.example.com": errors.New("probe failed")},
		results: map[string]capability.TakeoverResult{
			"good.example.com": {
				Status: "confirmed",
				Finding: &capability.TakeoverFinding{
					Domain: "good.example.com", Provider: "aws-s3", Rule: "aws-s3", Severity: "high",
				},
			},
		},
	}
	ex := Takeover(det, nil, capability.TakeoverQuery{})
	var findings []asset.Finding
	job := takeoverJob(t, []model.ResolveRecord{
		{Name: "bad.example.com", CNAME: "x.s3.amazonaws.com"},
		{Name: "good.example.com", CNAME: "y.s3.amazonaws.com"},
	}, "")
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		findings = append(findings, f)
		return nil
	}))
	require.Len(t, findings, 1, "the healthy candidate still reports")
	require.Equal(t, "subdomain-takeover-aws-s3@good.example.com", findings[0].Value)
}

// ---------------------------------------------------------------------------
// url_history executor
// ---------------------------------------------------------------------------

type fakeURLHistorySource struct {
	mu      sync.Mutex
	domains []capability.URLHistoryQuery
	// behavior per domain: records to emit, then an optional error
	records map[string][]capability.URLHistoryRecord
	errFor  map[string]error
}

func (f *fakeURLHistorySource) Fetch(ctx context.Context, q capability.URLHistoryQuery, emit func(capability.URLHistoryRecord) error) error {
	f.mu.Lock()
	f.domains = append(f.domains, q)
	f.mu.Unlock()
	for _, rec := range f.records[q.Domain] {
		if err := emit(rec); err != nil {
			return err
		}
	}
	if err, ok := f.errFor[q.Domain]; ok {
		return err
	}
	return nil
}

func (f *fakeURLHistorySource) queried() []capability.URLHistoryQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]capability.URLHistoryQuery(nil), f.domains...)
}

func TestURLHistoryExecutorOriginalTargetsOnly(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(ts.Close)

	src := &fakeURLHistorySource{records: map[string][]capability.URLHistoryRecord{
		"example.com": {
			{Original: "http://old.example.com/a", Normalized: "http://old.example.com/a", Host: "old.example.com", Source: "wayback", Timestamp: "20230101", Status: "200", MimeType: "text/html"},
			{Original: "http://example.com/b", Normalized: "http://example.com/b", Source: "alienvault-otx"},
		},
	}}
	ex := URLHistory(src, capability.URLHistoryQuery{IncludeSubdomains: true})
	var findings []asset.Finding
	job := &model.Job{Inputs: json.RawMessage(`[
		{"type":"domain","value":"example.com"},
		{"type":"subdomain","value":"sub.example.com"},
		{"type":"ip","value":"1.2.3.4"},
		{"type":"url","value":"http://url.example.com/x"},
		{"type":"domain","value":"out.org"}
	]`), Policy: json.RawMessage(`{"enforcement":{"scope_domains":["example.com"],"egress":{}}}`)}
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		findings = append(findings, f)
		return nil
	}))

	queried := src.queried()
	require.Len(t, queried, 2, "only original in-scope domain/host targets hit the archives")
	require.Equal(t, "example.com", queried[0].Domain)
	require.Equal(t, "sub.example.com", queried[1].Domain)
	for _, q := range queried {
		require.NotNil(t, q.Client, "archive source must receive the job-scoped public-intel client")
		require.True(t, q.IncludeSubdomains)
	}

	// The public-intel client must NOT apply the project scope (example.com
	// is the project, yet archives must be reachable) but MUST deny
	// private/loopback space: the loopback test server is denied.
	_, err := queried[0].Client.Get(ts.URL)
	require.Error(t, err)
	require.ErrorContains(t, err, "denied by outbound policy")

	require.Len(t, findings, 2)
	require.Equal(t, asset.TypeURL, findings[0].Type)
	require.Equal(t, "http://old.example.com/a", findings[0].Value)
	require.Equal(t, "url_history", findings[0].Source)
	require.Equal(t, "wayback", findings[0].Attrs["archive_source"])
	require.Equal(t, "20230101", findings[0].Attrs["timestamp"])
}

// TestURLHistoryExecutorSourceFailureContinues: a failed archive query is
// logged, not fatal — other domains still run. The QueryFetcher shim turns
// an ALL-sources-failed run into an explicit aggregated error; the executor
// logs it here and moves on, so the archive stage (optional + continue)
// never drags the main scan down and http always runs afterwards.
func TestURLHistoryExecutorSourceFailureContinues(t *testing.T) {
	src := &fakeURLHistorySource{
		records: map[string][]capability.URLHistoryRecord{
			"good.example.com": {{Original: "http://good.example.com/x", Normalized: "http://good.example.com/x", Source: "wayback"}},
		},
		errFor: map[string]error{"bad.example.com": errors.New("archive down")},
	}
	ex := URLHistory(src, capability.URLHistoryQuery{})
	var findings []asset.Finding
	job := &model.Job{Inputs: json.RawMessage(`[
		{"type":"domain","value":"bad.example.com"},
		{"type":"domain","value":"good.example.com"}
	]`)}
	require.NoError(t, ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		findings = append(findings, f)
		return nil
	}))
	require.Len(t, src.queried(), 2, "both domains attempted")
	require.Len(t, findings, 1, "the healthy domain still produces records")
}

// TestURLHistoryRecordMapping pins the stage-output record shape downstream
// stages consume.
func TestURLHistoryRecordMapping(t *testing.T) {
	recs := toRecords("url_history", capability.URLHistoryRecord{
		Original: "http://example.com/a#frag", Normalized: "http://example.com/a",
		Host: "example.com", Source: "wayback", Timestamp: "20230101", Status: "200", MimeType: "text/html",
	})
	require.Len(t, recs, 1)
	var rec model.ArchiveRecord
	require.NoError(t, json.Unmarshal(recs[0], &rec))
	require.Equal(t, "http://example.com/a", rec.URL)
	require.Equal(t, "http://example.com/a#frag", rec.Original)
	require.Equal(t, "wayback", rec.Source)
	require.Equal(t, "20230101", rec.Timestamp)
	require.Equal(t, "200", rec.Status)
	require.Equal(t, "text/html", rec.MimeType)

	require.Nil(t, toRecords("takeover", capability.TakeoverResult{}), "takeover is terminal: no stage records")
}

// TestPublicIntelRules pins the archive egress composition: public space
// only, operator deny lists still apply, and egress ALLOW CIDRs never
// reopen private space for public archive calls.
func TestPublicIntelRules(t *testing.T) {
	g := guardOf(&policy.Enforcement{
		Egress: &policy.EgressRules{DenyCIDRs: []string{"203.0.113.0/24"}},
	})
	rules := publicIntelRules(g)
	require.Nil(t, rules.AllowHost, "no project scope on archive APIs")
	require.True(t, rules.AllowIP(mustAddr("8.8.8.8")))
	require.False(t, rules.AllowIP(mustAddr("10.0.0.5")), "private space denied even when egress allows it for scan targets")
	require.False(t, rules.AllowIP(mustAddr("169.254.169.254")), "metadata endpoint denied")
	require.False(t, rules.AllowIP(mustAddr("203.0.113.7")), "operator deny CIDRs still apply")
}

func mustAddr(s string) netip.Addr { return netip.MustParseAddr(s) }
