package urlhistory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// staticSource is a test Source that emits canned records and can be told
// to fail or block, so aggregation semantics are tested without network.
type staticSource struct {
	name    string
	records []string // raw URLs
	cursor  string   // returned on natural completion
	// replay is returned when the emit callback stops (the Source
	// contract's replay cursor); "" means restart from the first request.
	replay string
	fail   error         // returned instead of emitting when set
	block  chan struct{} // when non-nil, Fetch blocks until it is closed
	delay  time.Duration
}

func (s *staticSource) Name() string { return s.name }

func (s *staticSource) Fetch(ctx context.Context, env Env, q SourceQuery, emit func(Record) error) (string, error) {
	if s.block != nil {
		select {
		case <-s.block:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if s.delay > 0 {
		delay(ctx, s.delay)
	}
	if s.fail != nil {
		return "", s.fail
	}
	for _, raw := range s.records {
		if err := ctx.Err(); err != nil {
			return "", ctx.Err()
		}
		if err := emit(Record{Source: s.name, Original: raw}); err != nil {
			return s.replay, err
		}
	}
	return s.cursor, nil
}

func newFetcher(t *testing.T, sources ...Source) *Fetcher {
	t.Helper()
	f, err := New(Config{
		Client:            &http.Client{Timeout: 5 * time.Second},
		Sources:           sources,
		SourceConcurrency: 1,
	})
	require.NoError(t, err)
	return f
}

func TestFetchAggregatesDedupesAndFilters(t *testing.T) {
	a := &staticSource{name: "a", records: []string{
		"http://example.com/",
		"http://EXAMPLE.com:80/#frag", // normalizes to the first URL
		"https://example.com/secure",
		"http://other-domain.com/out", // out of scope
		"http://sub.example.com/sub",  // subdomain, subs off
		"data:text/html;base64,AAAA",  // non-http scheme
		"javascript:void(0)",          // non-http scheme
		"mailto:x@example.com",        // non-http scheme
		"http://example.com/logo.png", // static asset
		"::::not a url",               // unparseable junk
	}}
	b := &staticSource{name: "b", records: []string{
		"https://example.com/secure", // cross-source duplicate
		"http://example.com/only-b",
	}}

	res, err := newFetcher(t, a, b).Fetch(context.Background(), Query{Domain: "example.com", DropStatic: true})
	require.NoError(t, err)
	require.Empty(t, res.Errors)
	require.NotNil(t, res.Cursors)

	var got []string
	for _, r := range res.Records {
		got = append(got, r.Normalized)
		require.Equal(t, r.Source, sourceOf(res, r.Normalized))
	}
	require.Equal(t, []string{
		"http://example.com/",
		"https://example.com/secure",
		"http://example.com/only-b",
	}, got)

	first := res.Records[0]
	require.Equal(t, "http://example.com/", first.Original)
	require.Equal(t, "example.com", first.Host)
	require.Equal(t, "a", first.Source)
}

func sourceOf(res *Result, normalized string) string {
	for _, r := range res.Records {
		if r.Normalized == normalized {
			return r.Source
		}
	}
	return ""
}

func TestFetchSubdomainsAndNormalization(t *testing.T) {
	a := &staticSource{name: "a", records: []string{
		"http://sub.example.com/x",
		"http://deep.sub.example.com/y",
		"http://notexample.com/z",       // suffix trick must not match
		"http://example.com.evil.com/w", // suffix trick must not match
	}}
	res, err := newFetcher(t, a).Fetch(context.Background(), Query{Domain: "https://Example.com", IncludeSubdomains: true})
	require.NoError(t, err)
	require.Len(t, res.Records, 2)
	require.Equal(t, "http://sub.example.com/x", res.Records[0].Normalized)
	require.Equal(t, "sub.example.com", res.Records[0].Host)
	require.Equal(t, "deep.sub.example.com", res.Records[1].Host)

	// With subdomains off only the bare domain survives.
	res, err = newFetcher(t, a).Fetch(context.Background(), Query{Domain: "example.com"})
	require.NoError(t, err)
	require.Empty(t, res.Records)

	// Normalization details: default port dropped, fragment stripped,
	// non-default port kept, empty path becomes "/".
	n, err := newFetcher(t, &staticSource{name: "a", records: []string{
		"http://example.com:8080/a?b=1",
	}}).Fetch(context.Background(), Query{Domain: "example.com"})
	require.NoError(t, err)
	require.Len(t, n.Records, 1)
	require.Equal(t, "http://example.com:8080/a?b=1", n.Records[0].Normalized)
	require.Equal(t, "example.com:8080", n.Records[0].Host)
}

func TestFetchPartialFailureIsVisible(t *testing.T) {
	a := &staticSource{name: "a", records: []string{"http://example.com/ok"}}
	b := &staticSource{name: "b", fail: fmt.Errorf("backend exploded")}

	res, err := newFetcher(t, a, b).Fetch(context.Background(), Query{Domain: "example.com"})
	require.NoError(t, err, "one source failing must not fail the run")
	require.Len(t, res.Records, 1)
	require.Equal(t, "http://example.com/ok", res.Records[0].Normalized)
	require.Len(t, res.Errors, 1)
	require.Equal(t, "b", res.Errors[0].Source)
	require.Contains(t, res.Errors[0].Err, "backend exploded")
}

func TestFetchAllSourcesFailingIsNotSilent(t *testing.T) {
	a := &staticSource{name: "a", fail: errors.New("down")}
	b := &staticSource{name: "b", fail: errors.New("down too")}
	res, err := newFetcher(t, a, b).Fetch(context.Background(), Query{Domain: "example.com"})
	require.NoError(t, err)
	require.Empty(t, res.Records)
	require.Len(t, res.Errors, 2, "total failure must be reported, not look like an empty archive")
}

func TestFetchLimits(t *testing.T) {
	urls := func(prefix string, n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("http://example.com/%s%d", prefix, i)
		}
		return out
	}
	a := &staticSource{name: "a", records: urls("a-", 5)}
	b := &staticSource{name: "b", records: urls("b-", 5)}

	// Per-source limit 2 => at most 4 records. A budget stop yields the
	// REPLAY cursor ("" here = restart); a forward token like "a-more"
	// would skip the undelivered records of the stopped page.
	res, err := newFetcher(t, a, b).Fetch(context.Background(), Query{Domain: "example.com", LimitPerSource: 2})
	require.NoError(t, err)
	require.Len(t, res.Records, 4)
	require.Empty(t, res.Errors)
	require.Contains(t, res.Cursors, "a")
	require.Empty(t, res.Cursors["a"], "replay cursor: restart from the first request")
	require.Contains(t, res.Cursors, "b")
	require.Empty(t, res.Cursors["b"])

	// Total limit 3 stops the aggregation early; ErrStop is not an error.
	a2 := &staticSource{name: "a", records: urls("a-", 5)}
	b2 := &staticSource{name: "b", records: urls("b-", 5)}
	res, err = newFetcher(t, a2, b2).Fetch(context.Background(), Query{Domain: "example.com", TotalLimit: 3})
	require.NoError(t, err)
	require.Len(t, res.Records, 3)
	require.Empty(t, res.Errors)
	require.Contains(t, res.Cursors, "a")
	require.Empty(t, res.Cursors["a"])
	require.Contains(t, res.Cursors, "b")
	require.Empty(t, res.Cursors["b"])
}

// TestBudgetStopResumeDoesNotLoseRecords is the core replay-cursor test:
// each real source serves 5 records; a first run capped at 2 records stops
// mid-page and must return a REPLAY cursor, so the resumed run re-delivers
// the in-flight page and the union of both runs covers all 5 records —
// nothing skipped, replay idempotent via Normalized dedupe.
func TestBudgetStopResumeDoesNotLoseRecords(t *testing.T) {
	waybackTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
          ["original","timestamp","status","mimetype"],
          ["http://example.com/w0","20230101","200","text/html"],
          ["http://example.com/w1","20230102","200","text/html"],
          ["http://example.com/w2","20230103","200","text/html"],
          ["http://example.com/w3","20230104","200","text/html"],
          ["http://example.com/w4","20230105","200","text/html"],
          ["rk-final"]
        ]`))
	}))
	t.Cleanup(waybackTS.Close)

	ccPage := func(page string) string {
		switch page {
		case "", "0":
			return `{"url":"http://example.com/c0","timestamp":"20240101"}` + "\n" +
				`{"url":"http://example.com/c1","timestamp":"20240102"}` + "\n" +
				`{"url":"http://example.com/c2","timestamp":"20240103"}` + "\n"
		case "1":
			return `{"url":"http://example.com/c3","timestamp":"20240104"}` + "\n" +
				`{"url":"http://example.com/c4","timestamp":"20240105"}` + "\n"
		default:
			return " \n"
		}
	}
	ccTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(ccPage(r.URL.Query().Get("page"))))
	}))
	t.Cleanup(ccTS.Close)

	otxTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		switch offset {
		case 0:
			_, _ = w.Write([]byte(`{"has_next":true,"url_list":[
              {"url":"http://example.com/o0","date":"2024-01-01"},
              {"url":"http://example.com/o1","date":"2024-01-02"},
              {"url":"http://example.com/o2","date":"2024-01-03"}
            ]}`))
		default:
			_, _ = w.Write([]byte(`{"has_next":false,"url_list":[
              {"url":"http://example.com/o3","date":"2024-01-04"},
              {"url":"http://example.com/o4","date":"2024-01-05"}
            ]}`))
		}
	}))
	t.Cleanup(otxTS.Close)

	cases := []struct {
		name   string
		src    Source
		cursor string
	}{
		{"wayback", NewWaybackSource(waybackTS.URL), "wayback"},
		{"commoncrawl", NewCommonCrawlSource(ccTS.URL), "commoncrawl"},
		{"alienvault-otx", NewOTXSource(otxTS.URL), "alienvault-otx"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFetcher(t, tc.src)

			// Phase 1: budget of 2 stops mid-page.
			r1, err := f.Fetch(context.Background(), Query{Domain: "example.com", TotalLimit: 2})
			require.NoError(t, err)
			require.Len(t, r1.Records, 2)
			require.Empty(t, r1.Errors)
			require.Contains(t, r1.Cursors, tc.cursor, "a budget stop must leave a resumable cursor")

			// Phase 2: resume with the replay cursor and a bigger budget.
			r2, err := f.Fetch(context.Background(), Query{
				Domain:     "example.com",
				TotalLimit: 10,
				Cursor:     map[string]string{tc.cursor: r1.Cursors[tc.cursor]},
			})
			require.NoError(t, err)
			require.Empty(t, r2.Errors)

			// Union across runs by Normalized: replay must not lose or
			// skip any record.
			seen := map[string]bool{}
			for _, r := range r1.Records {
				seen[r.Normalized] = true
			}
			for _, r := range r2.Records {
				seen[r.Normalized] = true
			}
			require.Len(t, seen, 5, "resume must not skip or lose records")
			for _, r := range r1.Records {
				require.True(t, containsNormalized(r2.Records, r.Normalized),
					"the resumed run must re-deliver the replayed page's already-seen records")
			}
		})
	}
}

func containsNormalized(records []Record, normalized string) bool {
	for _, r := range records {
		if r.Normalized == normalized {
			return true
		}
	}
	return false
}

func TestFetchCursorPlumbing(t *testing.T) {
	var gotCursor atomic.Value
	a := &staticSource{name: "a", cursor: "a-next"}
	wrapped := cursorRecorder{Source: a, seen: &gotCursor}
	res, err := newFetcher(t, wrapped).Fetch(context.Background(), Query{
		Domain: "example.com",
		Cursor: map[string]string{"a": "seed"},
	})
	require.NoError(t, err)
	require.Equal(t, "seed", gotCursor.Load())
	require.Equal(t, "a-next", res.Cursors["a"])
}

type cursorRecorder struct {
	Source
	seen *atomic.Value
}

func (c cursorRecorder) Fetch(ctx context.Context, env Env, q SourceQuery, emit func(Record) error) (string, error) {
	c.seen.Store(q.Cursor)
	return c.Source.Fetch(ctx, env, q, emit)
}

func TestFetchContextCancel(t *testing.T) {
	fast := &staticSource{name: "fast", records: []string{"http://example.com/fast"}}
	slow := &staticSource{name: "slow", block: make(chan struct{})}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var res *Result
	var err error
	go func() {
		defer close(done)
		f, _ := New(Config{
			Client:            &http.Client{Timeout: 5 * time.Second},
			Sources:           []Source{slow, fast},
			SourceConcurrency: 1,
		})
		res, err = f.Fetch(ctx, Query{Domain: "example.com"})
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done

	require.ErrorIs(t, err, context.Canceled)
	require.NotNil(t, res)
	require.Empty(t, res.Records, "cancelled before the fast source started: sources honour ctx")
	require.Len(t, res.Errors, 2, "both sources report the cancellation")
	for _, se := range res.Errors {
		require.Contains(t, se.Err, context.Canceled.Error())
	}
}

func TestFetchCancelMidRunKeepsPartialResults(t *testing.T) {
	// fast runs first and completes; slow is blocked. Cancelling must
	// keep the fast records and mark the slow source as failed.
	fast := &staticSource{name: "fast", records: []string{"http://example.com/fast"}}
	slow := &staticSource{name: "slow", block: make(chan struct{})}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var res *Result
	var err error
	go func() {
		defer close(done)
		f, _ := New(Config{
			Client:            &http.Client{Timeout: 5 * time.Second},
			Sources:           []Source{fast, slow},
			SourceConcurrency: 1,
		})
		res, err = f.Fetch(ctx, Query{Domain: "example.com"})
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-done

	require.ErrorIs(t, err, context.Canceled)
	require.Len(t, res.Records, 1, "completed sources must survive a cancel")
	require.Equal(t, "http://example.com/fast", res.Records[0].Normalized)
	require.Len(t, res.Errors, 1)
	require.Equal(t, "slow", res.Errors[0].Source)
}

func TestFetchPageDelayIsHonoured(t *testing.T) {
	// Two pages with a delay: the run takes at least the delay once.
	pages := [][]byte{
		[]byte(`{"has_next":true,"url_list":[{"url":"http://example.com/1"}]}`),
		[]byte(`{"has_next":false,"url_list":[{"url":"http://example.com/2"}]}`),
	}
	var hits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := hits.Add(1) - 1
		if int(i) < len(pages) {
			_, _ = w.Write(pages[i])
		}
	}))
	t.Cleanup(ts.Close)

	f, err := New(Config{
		Client:    ts.Client(),
		Sources:   []Source{NewOTXSource(ts.URL)},
		PageDelay: 80 * time.Millisecond,
	})
	require.NoError(t, err)
	start := time.Now()
	res, err := f.Fetch(context.Background(), Query{Domain: "example.com"})
	require.NoError(t, err)
	require.GreaterOrEqual(t, time.Since(start), 80*time.Millisecond, "PageDelay must pause between pages")
	require.Len(t, res.Records, 2)
	require.Empty(t, res.Errors)
}

func TestFetchInputValidation(t *testing.T) {
	f := newFetcher(t, &staticSource{name: "a"})
	_, err := f.Fetch(context.Background(), Query{Domain: ""})
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid domain")

	_, err = f.Fetch(context.Background(), Query{Domain: "localhost"})
	require.Error(t, err, "a host without a dot is not a domain")

	_, err = New(Config{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "Client")
}

func TestDefaultSourcesEndpoints(t *testing.T) {
	srcs := DefaultSources()
	require.Len(t, srcs, 2)
	names := make([]string, 0, len(srcs))
	for _, s := range srcs {
		names = append(names, s.Name())
	}
	require.ElementsMatch(t, []string{"wayback", "alienvault-otx"}, names)
}

func TestNormalizeURLCornerCases(t *testing.T) {
	cases := map[string]struct {
		norm string
		host string
		ok   bool
	}{
		"http://example.com":                      {"http://example.com/", "example.com", true},
		"HTTP://EXAMPLE.COM:80/a#frag":            {"http://example.com/a", "example.com", true},
		"https://example.com:443/":                {"https://example.com/", "example.com", true},
		"https://example.com:8443/x?y=2":          {"https://example.com:8443/x?y=2", "example.com:8443", true},
		"https://user:pw@example.com/x":           {"https://example.com/x", "example.com", true},
		"https://example.com./x":                  {"https://example.com/x", "example.com", true},
		"data:text/html,hi":                       {"", "", false},
		"javascript:alert(1)":                     {"", "", false},
		"ftp://example.com/f":                     {"", "", false},
		"mailto:a@b.c":                            {"", "", false},
		"http:///nohost":                          {"", "", false},
		"   http://example.com/space  ":           {"http://example.com/space", "example.com", true},
		"http://192.168.1.1:8080/admin":           {"http://192.168.1.1:8080/admin", "192.168.1.1:8080", true},
		"http://xn--bcher-kva.example.com/ümlaut": {"http://xn--bcher-kva.example.com/%C3%BCmlaut", "xn--bcher-kva.example.com", true},
	}
	for raw, want := range cases {
		norm, host, _, ok := normalizeURL(raw)
		require.Equal(t, want.ok, ok, "raw=%q", raw)
		if want.ok {
			require.Equal(t, want.norm, norm, "raw=%q", raw)
			require.Equal(t, want.host, host, "raw=%q", raw)
		}
	}
}

func TestIsStatic(t *testing.T) {
	static := staticExts(Query{DropStatic: true})
	require.NotEmpty(t, static)
	require.True(t, isStatic("http://example.com/img/logo.PNG", static))
	require.True(t, isStatic("http://example.com/style.css?v=2", static))
	require.False(t, isStatic("http://example.com/app.js", static), "js is a recon target, not dropped by default")
	require.False(t, isStatic("http://example.com/api/users", static))
	require.False(t, isStatic("http://example.com/?img=png", static))
	require.Nil(t, staticExts(Query{}))
}
