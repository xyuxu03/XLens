package runtimecrawl

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// findTestChrome resolves a local Chrome/Chromium binary for the runtime
// integration tests: an explicit env override, the standard install paths,
// then the playwright cache (common on dev machines and this workspace's CI
// image). No path found → a hard skip with an explicit message: these tests
// never install browsers and never touch the public internet.
func findTestChrome(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("XL_RUNTIME_CRAWL_CHROME_PATH"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		t.Fatalf("XL_RUNTIME_CRAWL_CHROME_PATH=%q is not readable", p)
	}
	if p, ok := launcher.LookPath(); ok {
		return p
	}
	home, err := os.UserHomeDir()
	if err == nil {
		matches, _ := filepath.Glob(filepath.Join(home, ".cache", "ms-playwright", "chromium-*", "chrome-linux64", "chrome"))
		sort.Strings(matches)
		if len(matches) > 0 {
			return matches[len(matches)-1]
		}
	}
	t.Skip("no local chrome/chromium found: set XL_RUNTIME_CRAWL_CHROME_PATH or install one — runtime browser integration skipped")
	return ""
}

// captureBuffer is a slog sink that keeps every rendered line so tests can
// assert secrets stay out of logs.
type captureBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *captureBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(p)
}

func (c *captureBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// spaFixture is the crawl target: a lazy-loading tab menu, a hash route, a
// real form, a dangerous logout-ish link and a cross-origin CDN script. The
// handlers count destructive touches (the things this adapter must never
// do) and plant canaries in response bodies and cookies (things that must
// never reach CrawlResults or logs).
type spaFixture struct {
	server *httptest.Server
	cdn    *httptest.Server

	mu   sync.Mutex
	hits map[string]int
}

func newSPAFixture(t *testing.T) *spaFixture {
	t.Helper()
	f := &spaFixture{hits: map[string]int{}}
	track := func(path string) {
		f.mu.Lock()
		f.hits[path]++
		f.mu.Unlock()
	}

	// A SECOND origin for the CDN script. The loopback alias 127.0.0.2
	// makes it a genuinely different host (not just another port), which is
	// what the cross-origin script story needs. Unavailable on this box →
	// skip; the scope logic already has full unit coverage.
	cdnListener, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Skipf("cannot bind 127.0.0.2 for the cross-origin fixture: %v", err)
	}
	cdnURL := "http://" + cdnListener.Addr().String()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Set-Cookie", "session=XLENS-CANARY-cookie-8f31; Path=/; HttpOnly")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><head><title>xlens spa</title>
<script src="` + cdnURL + `/cdn-app.js"></script>
</head><body>
<nav>
<a href="/docs">Docs</a>
<a id="hashroute" href="#/about">About</a>
<div role="tab" onclick="loadLazy()">Lazy tab</div>
<div role="tab" aria-label="Logout" onclick="fetch('/api/GOTCHAlogout')">Danger tab</div>
<a class="menu-item" href="/logout">Logout link</a>
</nav>
<form action="/session" method="post">
<input name="username"><input name="password" type="password">
<button name="go" type="submit">Go</button>
</form>
<script>
// Body canary: runtime code must never let this string into results/logs.
document.body.dataset.canary = "XLENS-CANARY-body";
function loadLazy(){
  fetch('/api/items?x=1&view=a').then(function(){
    return fetch('/api/items?x=2&view=b');
  }).then(function(){
    return fetch('/api/secret');
  });
}
fetch('/api/secret');
</script>
</body></html>`))
		case "/docs":
			track("/docs")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body>docs page</body></html>`))
		case "/api/items":
			track("/api/items")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fmt.Sprintf(`{"items":[],"hint-for-#%s#":"XLENS-CANARY-items"}`, r.URL.Query().Get("view"))))
		case "/api/secret":
			track("/api/secret")
			w.Header().Set("Set-Cookie", "token=XLENS-CANARY-token-0d17; HttpOnly")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"secret":"XLENS-CANARY-secret"}`))
		case "/session":
			track("/session")
			w.WriteHeader(http.StatusNoContent)
		case "/logout", "/api/GOTCHAlogout":
			track(r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		default:
			track("unexpected:" + r.URL.Path)
			http.NotFound(w, r)
		}
	})
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)

	cdnMux := http.NewServeMux()
	cdnMux.HandleFunc("/cdn-app.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = w.Write([]byte(`window.cdncanary = "XLENS-CANARY-cdn";`))
	})
	f.cdn = &httptest.Server{Listener: cdnListener, Config: &http.Server{Handler: cdnMux}}
	f.cdn.Start()
	t.Cleanup(f.cdn.Close)
	return f
}

func hitCount(t *testing.T, f *spaFixture, path string) int {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[path]
}

type crawlResult = capability.CrawlResult

func testAdapter(t *testing.T) (*Adapter, *captureBuffer) {
	t.Helper()
	buf := &captureBuffer{}
	log := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := Config{
		ChromePath:       findTestChrome(t),
		PageTimeout:      15 * time.Second,
		ClickTimeout:     4 * time.Second,
		NetworkIdle:      600 * time.Millisecond,
		MaxPages:         6,
		MaxInteractions:  6,
		MaxClicksPerPage: 4,
		TotalTimeout:     90 * time.Second,
	}
	return New(cfg, log), buf
}

func finds(results []crawlResult, prefix, tag string) []crawlResult {
	var out []crawlResult
	for _, r := range results {
		if strings.HasPrefix(r.URL, prefix) && r.Tag == tag {
			out = append(out, r)
		}
	}
	return out
}

func TestBrowserCrawlSPAIntegration(t *testing.T) {
	f := newSPAFixture(t)
	adapter, logBuf := testAdapter(t)
	root := f.server.URL

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()

	var results []crawlResult
	err := adapter.Crawl(ctx, capability.CrawlQuery{Root: root, FormExtraction: true}, func(r crawlResult) error {
		results = append(results, r)
		return nil
	})
	for _, r := range results {
		t.Logf("RESULT %s | %s | %s | status=%d | forms=%d", r.URL, r.Method, r.Tag, r.StatusCode, len(r.Forms))
	}
	require.NoError(t, err)
	require.NotEmpty(t, results)

	find := func(path string) []crawlResult {
		var out []crawlResult
		for _, r := range results {
			if strings.Contains(r.URL, path) {
				out = append(out, r)
			}
		}
		return out
	}

	for _, r := range results {
		require.Equal(t, "runtime", r.Source, "every result must carry the stable runtime source")
		require.Contains(t, []string{"document", "xhr", "fetch", "script", "dom", "form", "route", "popup"}, r.Tag)
	}

	// 1. Runtime XHR surface: the lazy tab click reveals /api/items and
	// /api/secret (runtime endpoints a static engine never sees).
	require.NotEmpty(t, find("/api/secret"), "runtime XHR /api/secret must be discovered")

	items := find("/api/items")
	require.NotEmpty(t, items, "lazy tab click must reveal the XHR endpoint")
	require.Len(t, items, 1, "duplicate query values must not explode: got %v", items)
	// CDP reports fetch() calls as the "Fetch" resource type and raw XHR as
	// "XHR" — both are the runtime request surface; the sub-tag preserves
	// the browser's own classification.
	require.Contains(t, []string{"xhr", "fetch"}, items[0].Tag)
	// The emitted URL is a REAL observed URL, not the collapsed template.
	require.Contains(t, items[0].URL, "/api/items?x=")
	require.NotContains(t, items[0].URL, "$n")

	// 2. Lazy route: the hash-route click records the SPA location.
	routes := find("#/about")
	require.Len(t, routes, 1, "hash route must be recorded exactly once, got %v", routes)
	require.Equal(t, "route", routes[0].Tag)
	require.True(t, strings.HasSuffix(routes[0].URL, "#/about"))

	// 3. Anchor navigation: /docs was enqueued and visited (its own
	// document record proves a real navigation happened).
	require.Equal(t, 1, hitCount(t, f, "/docs"))
	seenDoc := false
	for _, r := range find("/docs") {
		if r.Tag == "document" && r.StatusCode == 200 {
			seenDoc = true
		}
	}
	require.True(t, seenDoc, "/docs must be visited as a document with status 200")

	// 4. Forms: the action endpoint is a POST candidate; parameters ride
	// the root document record. The form was NEVER submitted.
	require.Equal(t, 0, hitCount(t, f, "/session"), "forms must never be submitted")
	actions := find("/session")
	require.NotEmpty(t, actions)
	require.Equal(t, "POST", actions[0].Method)
	require.Equal(t, "form", actions[0].Tag)
	var sessionForm *capability.CrawlForm
	for _, r := range finds(results, root+"/", "document") {
		for i := range r.Forms {
			if r.Forms[i].Action == root+"/session" {
				sessionForm = &r.Forms[i]
			}
		}
	}
	require.NotNil(t, sessionForm, "form parameters must ride the root document record")
	require.Equal(t, "POST", sessionForm.Method)
	require.ElementsMatch(t, []string{"username", "password", "go"}, sessionForm.Parameters)

	// 5. Dangerous interactions never happen: the logout lookalike tab is
	// not clicked and the logout link is not navigated (but remains a
	// passive observation).
	require.Equal(t, 0, hitCount(t, f, "/api/GOTCHAlogout"), "danger-name tabs must never be clicked")
	require.Equal(t, 0, hitCount(t, f, "/logout"), "dangerous links must never be navigated")

	// 6. Cross-origin CDN scripts never become formal results: the page
	// may load them (the gate allows it), only same-zone hosts are assets.
	require.Empty(t, find("/cdn-app.js"), "cross-origin scripts must not become CrawlResults")

	// 7. Root document observed with status 200.
	rootDocs := finds(results, root+"/", "document")
	require.NotEmpty(t, rootDocs)
	require.Equal(t, 200, rootDocs[0].StatusCode)

	// 8. Canary privacy: no response bodies, cookies, storage or
	// authorization values may appear in results or logs.
	var joined strings.Builder
	for _, r := range results {
		joined.WriteString(r.URL)
		joined.WriteString(" ")
	}
	logs := logBuf.String()
	for _, canary := range []string{
		"XLENS-CANARY-cookie-8f31",
		"XLENS-CANARY-secret",
		"XLENS-CANARY-body",
		"XLENS-CANARY-cdn",
		"XLENS-CANARY-items",
		"XLENS-CANARY-token-0d17",
	} {
		require.NotContains(t, joined.String(), canary, "canary %s leaked into results", canary)
		require.NotContains(t, logs, canary, "canary %s leaked into logs", canary)
	}
}

// TestBrowserCrawlBudgets pins the two query-driven caps: MaxResults stops
// the crawl clean (no error, no surplus emission) and MaxPages bounds
// navigations.
func TestBrowserCrawlBudgets(t *testing.T) {
	f := newSPAFixture(t)
	adapter, _ := testAdapter(t)
	root := f.server.URL
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()

	count := 0
	err := adapter.Crawl(ctx, capability.CrawlQuery{Root: root, MaxResults: 3}, func(crawlResult) error {
		count++
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 3, count)

	var results []crawlResult
	err = adapter.Crawl(ctx, capability.CrawlQuery{Root: root, MaxPages: 1}, func(r crawlResult) error {
		results = append(results, r)
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, finds(results, root+"/", "document"))
	require.Empty(t, finds(results, root+"/docs", "document"))
	require.Equal(t, 0, hitCount(t, f, "/docs"), "MaxPages=1 must not navigate a second page")
}

// TestBrowserCrawlQueryTimeoutIsBoundedAndChromeReleased asserts a hung
// root surfaces an explicit bounded error: q.Timeout/ctx cancellation must
// never turn into a silent success or an unbounded wait, and the Chrome
// process is released via the deferred shutdown.
func TestBrowserCrawlQueryTimeoutIsBoundedAndChromeReleased(t *testing.T) {
	chrome := findTestChrome(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(10 * time.Second) // hung server (srv.Close drains this quickly after)
		_, _ = w.Write([]byte("<html></html>"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.CloseClientConnections)
	t.Cleanup(srv.Close)

	buf := &captureBuffer{}
	log := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	a := New(Config{
		ChromePath:   chrome,
		PageTimeout:  3 * time.Second,
		ClickTimeout: 2 * time.Second,
		NetworkIdle:  300 * time.Millisecond,
		TotalTimeout: 60 * time.Second,
	}, log)

	start := time.Now()
	err := a.Crawl(context.Background(), capability.CrawlQuery{Root: srv.URL, Timeout: 8 * time.Second}, func(crawlResult) error { return nil })
	require.Error(t, err, "a hung root must surface an explicit error, not a fake empty success")
	require.Less(t, time.Since(start), 20*time.Second, "crawl must respect q.Timeout instead of hanging")
}

// TestBrowserCrawlEmitErrorPropagates: the adapter must never swallow an
// emit error — the downstream consumer owns the pipeline.
func TestBrowserCrawlEmitErrorPropagates(t *testing.T) {
	f := newSPAFixture(t)
	adapter, _ := testAdapter(t)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()

	emitErr := fmt.Errorf("emit-boom")
	var emitted int
	err := adapter.Crawl(ctx, capability.CrawlQuery{Root: f.server.URL}, func(crawlResult) error {
		emitted++
		return emitErr
	})
	require.Error(t, err)
	require.ErrorIs(t, err, emitErr)
	require.Equal(t, 1, emitted, "crawl must stop after the first emit error")
}
