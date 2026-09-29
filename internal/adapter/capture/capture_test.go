package capture

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func testScope(t *testing.T, domains ...string) *merger.Scope {
	t.Helper()
	s, err := merger.NewScope(domains, nil)
	require.NoError(t, err)
	return s
}

func testService(t *testing.T, st Store, scope *merger.Scope) *Service {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ca")
	svc, err := New(Config{
		Listen:    "127.0.0.1:0", // invalid for Start; ingester tests don't listen
		CADir:     dir,
		ProjectID: "proj_cap",
		Scope:     scope,
		Now:       time.Now,
	}, st, slog.Default())
	require.NoError(t, err)
	t.Cleanup(svc.Close)
	return svc
}

// TestIngesterEndpointAndScope guards the capture→asset mapping: in-scope
// hits become authoritative endpoints + url/webapp graph assets; out-of-scope
// hits are dropped when the project scope is non-empty; an empty scope
// accepts everything (ADR 0012 §A.4/§A.5).
func TestIngesterEndpointAndScope(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_cap", Name: "cap"}))

	svc := testService(t, st, testScope(t, "example.com"))
	svc.ing.ingest(ctx, capability.CapturedRequest{
		Method: "GET", URL: "https://api.example.com/v1/users",
		StatusCode: 200, ContentType: "application/json",
	})

	eps, err := st.ListEndpoints(ctx, model.EndpointQuery{ProjectID: "proj_cap"})
	require.NoError(t, err)
	require.Len(t, eps, 1)
	e := eps[0]
	require.Equal(t, "GET", e.Method)
	require.Equal(t, "https://api.example.com/v1/users", e.URL)
	require.Equal(t, "traffic_capture", e.Source)
	require.Equal(t, "authoritative", e.Confidence)
	require.Equal(t, 200, e.StatusCode)
	require.Equal(t, "application/json", e.ContentType)

	// URL asset + webapp origin landed in the graph.
	urls, err := st.ListAssets(ctx, asset.AssetQuery{ProjectID: "proj_cap", Types: []asset.Type{asset.TypeURL}})
	require.NoError(t, err)
	require.NotEmpty(t, urls)
	apps, err := st.ListAssets(ctx, asset.AssetQuery{ProjectID: "proj_cap", Types: []asset.Type{asset.TypeWebApp}})
	require.NoError(t, err)
	require.Len(t, apps, 1)
	require.Equal(t, "https://api.example.com", apps[0].Value)

	// Out-of-scope hit is dropped (non-empty scope).
	svc.ing.ingest(ctx, capability.CapturedRequest{
		Method: "GET", URL: "https://other.net/x", StatusCode: 200,
	})
	eps, err = st.ListEndpoints(ctx, model.EndpointQuery{ProjectID: "proj_cap"})
	require.NoError(t, err)
	require.Len(t, eps, 1)
	require.Equal(t, int64(1), svc.ing.dropped.Load())
	require.Equal(t, int64(1), svc.ing.captured.Load())
}

// TestIngesterCoalesce guards the 30s window: repeated hits on the same
// (method, url) do not re-write the endpoint row.
func TestIngesterCoalesce(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_cap", Name: "cap"}))
	svc := testService(t, st, nil) // unrestricted project
	for i := 0; i < 5; i++ {
		svc.ing.ingest(ctx, capability.CapturedRequest{
			Method: "GET", URL: "http://example.com/a", StatusCode: 200,
		})
	}
	require.Equal(t, int64(1), svc.ing.captured.Load())
	eps, err := st.ListEndpoints(ctx, model.EndpointQuery{ProjectID: "proj_cap"})
	require.NoError(t, err)
	require.Len(t, eps, 1)
}

// TestOnResponseFilter guards the callback exclusions: the proxy's own
// virtual host and non-HTTP schemes never reach the ingester.
func TestOnResponseFilter(t *testing.T) {
	st := mem.New()
	svc := testService(t, st, nil)
	svc.ing.selfHost = "127.0.0.1:8888"
	resp := func(method, url, host string) *http.Response {
		req, _ := http.NewRequest(method, url, nil)
		req.Host = host
		return &http.Response{StatusCode: 200, Request: req, Header: http.Header{}}
	}
	require.NoError(t, svc.onResponse(resp("GET", "http://proxify/x", "proxify"), nil))
	require.NoError(t, svc.onResponse(resp("GET", "http://127.0.0.1:8888/ca", "127.0.0.1:8888"), nil))
	require.NoError(t, svc.onResponse(resp("GET", "ftp://example.com/f", "example.com"), nil))
	// CONNECT is tunnel plumbing, never an endpoint.
	require.NoError(t, svc.onResponse(resp("CONNECT", "https://example.com:443", "example.com"), nil))
	// Real hit passes the filter and lands (worker is async — poll).
	require.NoError(t, svc.onResponse(resp("GET", "http://example.com/real", "example.com"), nil))
	require.Eventually(t, func() bool {
		return svc.ing.captured.Load() == 1
	}, 2*time.Second, 20*time.Millisecond)
}

// TestStatusCAPEM guards the operator surface: status reports the wiring and
// the CA downloads as PEM.
func TestStatusCAPEM(t *testing.T) {
	st := mem.New()
	svc := testService(t, st, nil)
	s := svc.Status()
	require.True(t, s.Enabled)
	require.Equal(t, "proj_cap", s.ProjectID)
	require.True(t, s.CAReady)

	pem, err := svc.CAPEM()
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(pem), "-----BEGIN CERTIFICATE-----"))
	require.Contains(t, string(pem), "-----END CERTIFICATE-----")
}

// TestCaptureProxyEndToEnd drives a REAL proxify listener: an httptest origin
// is fetched through the capture proxy; the endpoint row + url asset must
// appear in SQLite (the full ADR 0012 §A path).
func TestCaptureProxyEndToEnd(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "capture.db")
	require.NoError(t, storage.Migrate(ctx, dbPath))
	db, err := storage.Connect(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	st := storage.NewStore(db)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_e2e", Name: "e2e"}))

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello %s", r.URL.Path)
	}))
	t.Cleanup(origin.Close)

	// Pick a free port for the capture listener (bind-close-reuse; the
	// tiny race window is acceptable in tests).
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := probe.Addr().String()
	require.NoError(t, probe.Close())

	svc, err := New(Config{
		Listen:    addr,
		CADir:     filepath.Join(t.TempDir(), "ca"),
		ProjectID: "proj_e2e",
		Scope:     nil, // unrestricted
		Now:       time.Now,
	}, st, slog.Default())
	require.NoError(t, err)
	require.NoError(t, svc.Start())
	t.Cleanup(svc.Close)

	// One client request through the capture proxy.
	pu, err := neturl.Parse("http://" + addr)
	require.NoError(t, err)
	cl := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	res, err := cl.Get(origin.URL + "/captured")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, res.StatusCode)
	_ = res.Body.Close()

	require.Eventually(t, func() bool {
		return svc.ing.captured.Load() >= 1
	}, 5*time.Second, 50*time.Millisecond, "captured record did not land")

	eps, err := st.ListEndpoints(ctx, model.EndpointQuery{ProjectID: "proj_e2e"})
	require.NoError(t, err)
	require.NotEmpty(t, eps)
	found := false
	for _, e := range eps {
		if e.Method == "GET" && strings.HasSuffix(e.URL, "/captured") &&
			e.Source == "traffic_capture" && e.Confidence == "authoritative" {
			found = true
		}
	}
	require.True(t, found, "captured endpoint missing: %+v", eps)
}
