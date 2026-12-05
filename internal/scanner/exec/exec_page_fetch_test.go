package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/pagefetch"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ---------------------------------------------------------------------------
// fakes
// ---------------------------------------------------------------------------

// fakePageRecorder captures what the executor hands to the watch layer.
type fakePageRecorder struct {
	mu    sync.Mutex
	calls []capability.PageWatchFetch
	// onCall decides the response for call #i (nil → success with defaults).
	onCall []func(f capability.PageWatchFetch) (capability.PageWatchRecord, error)
}

func (r *fakePageRecorder) RecordPageWatchFetch(_ context.Context, f capability.PageWatchFetch) (capability.PageWatchRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := len(r.calls)
	r.calls = append(r.calls, f)
	if i < len(r.onCall) && r.onCall[i] != nil {
		return r.onCall[i](f)
	}
	return capability.PageWatchRecord{
		WatchID: "pw_1", Changed: true, ChangeKind: "body",
		Similarity: 0.5, BodyHash: "h" + fmt.Sprint(i), Length: int64(len(f.Body)),
		StatusCode: f.StatusCode, Recorded: true,
	}, nil
}

// pageJob builds a page_fetch job over raw target-set records.
func pageJob(t *testing.T, scanID string, targets []model.Target, policyJSON string) *model.Job {
	t.Helper()
	b, err := json.Marshal(targets)
	require.NoError(t, err)
	job := &model.Job{Inputs: b, ScanID: scanID, Capability: "page_fetch", InputKind: "targets"}
	if policyJSON != "" {
		job.Policy = json.RawMessage(policyJSON)
	}
	return job
}

// loopbackAllow lets the guarded client reach a local httptest server the
// same way a project egress allowlist would.
const loopbackAllow = `{"enforcement":{"scope_domains":["example.com"],"egress":{"allow_cidrs":["127.0.0.0/8"]}}}`

func collectFindings(t *testing.T, ex *Executor, job *model.Job) ([]asset.Finding, error) {
	t.Helper()
	var findings []asset.Finding
	err := ex.Execute(context.Background(), job, func(ctx context.Context, f asset.Finding) error {
		findings = append(findings, f)
		return nil
	})
	return findings, err
}

// ---------------------------------------------------------------------------
// end-to-end through the real pagefetch adapter (httptest, no public net)
// ---------------------------------------------------------------------------

// TestPageFetchExecutorEndToEnd drives one fetch through the guarded client
// and the real pagefetch adapter: auth headers reach the server, the recorder
// receives the raw body with scan metadata, and the URL observation is
// reduced through the normal page_fetch reducer with the watch provenance.
func TestPageFetchExecutorEndToEnd(t *testing.T) {
	var gotCookie, gotPath string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCookie = r.Header.Get("Cookie")
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html><body>v1</body></html>")
	}))
	t.Cleanup(ts.Close)

	rec := &fakePageRecorder{}
	ex := PageFetch(rec, pagefetch.NewCapabilityFactory(), capability.PageWatchFetchQuery{})
	job := pageJob(t, "scan_p1", []model.Target{{Type: model.TargetURL, Value: ts.URL + "/watched"}},
		`{"enforcement":{"scope_domains":["example.com"],"egress":{"allow_cidrs":["127.0.0.0/8"]}},"auth":{"cookies":"session=abc"}}`)
	findings, err := collectFindings(t, ex, job)
	require.NoError(t, err)

	// Project auth material rode the fetch.
	require.Equal(t, "session=abc", gotCookie)
	require.Equal(t, "/watched", gotPath)
	// The recorder got the raw body + scan metadata, resolved against the
	// ORIGINAL target URL.
	require.Len(t, rec.calls, 1)
	require.Equal(t, "scan_p1", rec.calls[0].ScanID)
	require.Equal(t, ts.URL+"/watched", rec.calls[0].URL)
	require.Equal(t, ts.URL+"/watched", rec.calls[0].AssetURL)
	require.Equal(t, "<html><body>v1</body></html>", string(rec.calls[0].Body))
	require.Equal(t, 200, rec.calls[0].StatusCode)
	require.Equal(t, "text/html; charset=utf-8", rec.calls[0].ContentType)

	// The URL observation flows through the reducer with the provenance.
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, asset.TypeURL, f.Type)
	require.Equal(t, ts.URL+"/watched", f.Value)
	require.Equal(t, "page_watch", f.Source)
	require.Equal(t, "page_watch", f.Attrs["source"])
	require.Equal(t, "pw_1", f.Attrs["watch_id"])
	require.Equal(t, 200, f.Attrs["status_code"])
	require.Equal(t, "body", f.Attrs["change_kind"])
	require.Equal(t, true, f.Attrs["changed"])
	require.Equal(t, float64(0.5), f.Attrs["similarity"])
	require.Equal(t, "h0", f.Attrs["body_hash"])
	require.Nil(t, f.Content, "the raw body must never ride the finding")
	require.NotEmpty(t, f.Relations, "watched URLs join the web-app graph")

	// Unchanged fetch (recorder says so) still emits the observation with
	// changed=false — nothing masquerades as anything else.
	rec2 := &fakePageRecorder{onCall: []func(capability.PageWatchFetch) (capability.PageWatchRecord, error){
		func(capability.PageWatchFetch) (capability.PageWatchRecord, error) {
			return capability.PageWatchRecord{WatchID: "pw_1", Changed: false, ChangeKind: "unchanged", Recorded: true, StatusCode: 200}, nil
		},
	}}
	ex2 := PageFetch(rec2, pagefetch.NewCapabilityFactory(), capability.PageWatchFetchQuery{})
	findings2, err := collectFindings(t, ex2, pageJob(t, "scan_p1", []model.Target{{Type: model.TargetURL, Value: ts.URL + "/watched"}}, loopbackAllow))
	require.NoError(t, err)
	require.Len(t, findings2, 1)
	require.Equal(t, false, findings2[0].Attrs["changed"])
	require.Equal(t, "unchanged", findings2[0].Attrs["change_kind"])
}

// TestPageFetchExecutorRedirectUsesFinalURL: a watched URL that redirects
// records the FINAL (post-redirect) URL as the asset while the watch lookup
// still keys on the requested URL.
func TestPageFetchExecutorRedirectUsesFinalURL(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			http.Redirect(w, r, "/new", http.StatusMovedPermanently)
		default:
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, "final body")
		}
	}))
	t.Cleanup(ts.Close)

	rec := &fakePageRecorder{}
	ex := PageFetch(rec, pagefetch.NewCapabilityFactory(), capability.PageWatchFetchQuery{})
	findings, err := collectFindings(t, ex, pageJob(t, "scan_p1", []model.Target{{Type: model.TargetURL, Value: ts.URL + "/old"}}, loopbackAllow))
	require.NoError(t, err)
	require.Len(t, rec.calls, 1)
	require.Equal(t, ts.URL+"/old", rec.calls[0].URL)
	require.Equal(t, ts.URL+"/new", rec.calls[0].AssetURL)
	require.Len(t, findings, 1)
	require.Equal(t, ts.URL+"/new", findings[0].Value)
	require.Equal(t, ts.URL+"/old", findings[0].Attrs["watched_url"])
}

// TestPageFetchExecutorNonTextFailsJob pins the explicit non-text error: a
// binary page must fail the job — never present itself as an unchanged page.
func TestPageFetchExecutorNonTextFailsJob(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', 0, 1, 2, 3})
	}))
	t.Cleanup(ts.Close)

	rec := &fakePageRecorder{}
	ex := PageFetch(rec, pagefetch.NewCapabilityFactory(), capability.PageWatchFetchQuery{})
	findings, err := collectFindings(t, ex, pageJob(t, "scan_p1", []model.Target{{Type: model.TargetURL, Value: ts.URL + "/logo.png"}}, loopbackAllow))
	require.Error(t, err)
	require.ErrorContains(t, err, "page fetch "+ts.URL+"/logo.png")
	require.ErrorContains(t, err, "unsupported content type")
	require.Empty(t, rec.calls, "a rejected body must never be recorded")
	require.Empty(t, findings, "a rejected body must never surface an observation")
}

// TestPageFetchExecutorRecorderErrorFailsJob: a watch-layer failure fails
// the job — asset history and watch history must not land in different
// places out of sight of each other.
func TestPageFetchExecutorRecorderErrorFailsJob(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "hello")
	}))
	t.Cleanup(ts.Close)

	rec := &fakePageRecorder{onCall: []func(capability.PageWatchFetch) (capability.PageWatchRecord, error){
		func(capability.PageWatchFetch) (capability.PageWatchRecord, error) {
			return capability.PageWatchRecord{}, errors.New("watch repo down")
		},
	}}
	ex := PageFetch(rec, pagefetch.NewCapabilityFactory(), capability.PageWatchFetchQuery{})
	findings, err := collectFindings(t, ex, pageJob(t, "scan_p1", []model.Target{{Type: model.TargetURL, Value: ts.URL + "/"}}, loopbackAllow))
	require.Error(t, err)
	require.ErrorContains(t, err, "page fetch record")
	require.ErrorContains(t, err, "watch repo down")
	require.Empty(t, findings, "no observation may land when the record half failed")
}

// TestPageFetchExecutorNoWatchStillObserves: a URL without a watch (watch
// deleted while the scan queued, or a manual page_watch pipeline run) still
// records the URL observation — with the gap explicit.
func TestPageFetchExecutorNoWatchStillObserves(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "plain")
	}))
	t.Cleanup(ts.Close)

	rec := &fakePageRecorder{onCall: []func(capability.PageWatchFetch) (capability.PageWatchRecord, error){
		func(capability.PageWatchFetch) (capability.PageWatchRecord, error) {
			return capability.PageWatchRecord{}, capability.ErrPageWatchNone
		},
	}}
	ex := PageFetch(rec, pagefetch.NewCapabilityFactory(), capability.PageWatchFetchQuery{})
	findings, err := collectFindings(t, ex, pageJob(t, "scan_p1", []model.Target{{Type: model.TargetURL, Value: ts.URL + "/"}}, loopbackAllow))
	require.NoError(t, err)
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, ts.URL+"/", f.Value)
	require.Empty(t, f.Attrs["watch_id"])
	require.Equal(t, false, f.Attrs["watch_recorded"])
	require.Equal(t, 200, f.Attrs["status_code"])
}

// ---------------------------------------------------------------------------
// scope / dedup / cap
// ---------------------------------------------------------------------------

// TestPageFetchExecutorScopeDedupAndTypes: out-of-scope URLs never fetch,
// duplicates fetch once, malformed and non-URL targets are skipped.
func TestPageFetchExecutorScopeDedupAndTypes(t *testing.T) {
	rec := &fakePageRecorder{}
	factory := &fakeFetcherFactory{fetcher: &fakeSensitiveFetcher{}}
	ex := PageFetch(rec, factory, capability.PageWatchFetchQuery{})
	job := pageJob(t, "scan_p1", []model.Target{
		{Type: model.TargetURL, Value: "https://a.example.com/x"},
		{Type: model.TargetURL, Value: "https://a.example.com/x"}, // duplicate
		{Type: model.TargetURL, Value: "https://evil.org/y"},      // out of scope
		{Type: model.TargetURL, Value: "/relative"},               // not absolute
		{Type: model.TargetDomain, Value: "b.example.com"},        // not a URL target
		{Type: model.TargetURL, Value: "https://b.example.com/"},
	}, `{"enforcement":{"scope_domains":["example.com"],"egress":{"deny_cidrs":["127.0.0.0/8"]}}}`)
	findings, err := collectFindings(t, ex, job)
	require.NoError(t, err)
	require.Len(t, rec.calls, 2, "in-scope, deduped URLs only: a.example.com/x + b.example.com/")
	require.Equal(t, "https://a.example.com/x", rec.calls[0].URL)
	require.Equal(t, "https://b.example.com/", rec.calls[1].URL)
	require.Len(t, findings, 2)

	// An empty scope is unrestricted: a loopback target fetches too (the
	// default egress policy only matters to the guarded client's dialer,
	// which the next test pins).
	loopback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(loopback.Close)
	fake := &fakeSensitiveFetcher{}
	exLo := PageFetch(rec, &fakeFetcherFactory{fetcher: fake}, capability.PageWatchFetchQuery{})
	_, err = collectFindings(t, exLo, pageJob(t, "scan_p1",
		[]model.Target{{Type: model.TargetURL, Value: loopback.URL + "/"}}, ""))
	require.NoError(t, err)
	require.Len(t, rec.calls, 3, "an unrestricted scope must reach the loopback target")
}

// TestPageFetchExecutorTargetCapWarns: the 200-target bound truncating a
// larger batch is a Warn with scan/stage and the dropped count — never a
// silent coverage hole, and never leaking target contents.
func TestPageFetchExecutorTargetCapWarns(t *testing.T) {
	rec := &fakePageRecorder{}
	factory := &fakeFetcherFactory{fetcher: &fakeSensitiveFetcher{}}
	ex := PageFetch(rec, factory, capability.PageWatchFetchQuery{})
	warns := newWarnCapture(t)

	targets := make([]model.Target, 0, maxPageFetchTargets+70)
	for i := range maxPageFetchTargets + 70 {
		targets = append(targets, model.Target{Type: model.TargetURL,
			Value: "https://a.example.com/p" + fmt.Sprint(i)})
	}
	job := pageJob(t, "scan_pf", targets, `{"enforcement":{"scope_domains":["example.com"],"egress":{}}}`)
	job.StageID = "st-pf"
	findings, err := collectFindings(t, ex, job)
	require.NoError(t, err)
	require.Len(t, rec.calls, maxPageFetchTargets, "the cap bounds the fetches")
	require.Len(t, findings, maxPageFetchTargets)

	log := warns.joined()
	require.Contains(t, log, "job targets truncated")
	require.Contains(t, log, "capability=page_fetch")
	require.Contains(t, log, "scan=scan_pf")
	require.Contains(t, log, "stage=st-pf")
	require.Contains(t, log, fmt.Sprintf("dropped=%d", 70))
	require.NotContains(t, log, "example.com/p", "truncation warnings carry counts, not URLs")
}

// TestPageFetchExecutorNoWarnUnderCap: a batch inside the bound stays silent.
func TestPageFetchExecutorNoWarnUnderCap(t *testing.T) {
	rec := &fakePageRecorder{}
	factory := &fakeFetcherFactory{fetcher: &fakeSensitiveFetcher{}}
	ex := PageFetch(rec, factory, capability.PageWatchFetchQuery{})
	warns := newWarnCapture(t)

	targets := []model.Target{{Type: model.TargetURL, Value: "https://a.example.com/a"}, {Type: model.TargetURL, Value: "https://a.example.com/b"}}
	_, err := collectFindings(t, ex, pageJob(t, "scan_pf", targets, `{"enforcement":{"scope_domains":["example.com"],"egress":{}}}`))
	require.NoError(t, err)
	require.NotContains(t, warns.joined(), "job targets truncated")
}

// TestPageFetchExecutorGuardedClientPinsGuardWiring: the fetcher is bound to
// the job-scoped guarded client — the local test server is denied by the
// egress policy exactly like it is for sensitive_scan.
func TestPageFetchExecutorGuardedClientPinsGuardWiring(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(ts.Close)

	factory := &fakeFetcherFactory{}
	ex := PageFetch(&fakePageRecorder{}, factory, capability.PageWatchFetchQuery{})
	_, err := collectFindings(t, ex, pageJob(t, "scan_p1",
		[]model.Target{{Type: model.TargetURL, Value: "https://a.example.com/"}},
		`{"enforcement":{"scope_domains":["example.com"],"egress":{"deny_cidrs":["127.0.0.0/8"]}}}`))
	require.NoError(t, err)
	require.Len(t, factory.clients, 1)
	require.NotNil(t, factory.clients[0])
	_, gerr := factory.clients[0].Get(ts.URL)
	require.Error(t, gerr)
	require.ErrorContains(t, gerr, "denied by outbound policy")
}
