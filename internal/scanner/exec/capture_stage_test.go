package exec_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/capture"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

// fakeCaptureDriver records sessions and replays a canned harvest the
// moment the executor's collector is wired.
type fakeCaptureDriver struct {
	mu        sync.Mutex
	sessions  int
	proxyURL  string
	upstreams []string
	harvest   []capability.CapturedRequest
}

type fakeCaptureSession struct {
	drv  *fakeCaptureDriver
	url  string
	once sync.Once
}

func (s *fakeCaptureSession) URL() string { return s.url }
func (s *fakeCaptureSession) Close() {
	s.once.Do(func() {
		s.drv.mu.Lock()
		defer s.drv.mu.Unlock()
		s.drv.sessions--
	})
}

func (d *fakeCaptureDriver) Session(upstream string, collect func(capability.CapturedRequest)) (capability.CaptureSession, error) {
	d.mu.Lock()
	d.sessions++
	d.upstreams = append(d.upstreams, upstream)
	url := d.proxyURL
	harvest := d.harvest
	d.mu.Unlock()
	for _, r := range harvest {
		collect(r)
	}
	return &fakeCaptureSession{drv: d, url: url}, nil
}

// capturingCrawlForCapture mirrors the crawler behavior inside a capture
// stage: crawls through the session proxy and emits one link.
type capturingCrawlForCapture struct {
	mu      sync.Mutex
	roots   []string
	proxy   string
	enabled bool
}

func (c *capturingCrawlForCapture) Crawl(_ context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	c.mu.Lock()
	c.roots = append(c.roots, q.Root)
	c.proxy = q.Proxy
	enabled := q.Headless
	c.mu.Unlock()
	c.enabled = enabled
	return emit(capability.CrawlResult{URL: q.Root + "/link", Method: "GET", Source: "dom"})
}

// TestTrafficCaptureInertByDefault guards the default-off contract: without
// the capability gate the stage completes with zero sessions, zero crawling
// (full_recon unchanged, 批次 B).
func TestTrafficCaptureInertByDefault(t *testing.T) {
	store := mem.New()
	drv := &fakeCaptureDriver{}
	crw := &capturingCrawlForCapture{}
	e := exec.TrafficCapture(crw, drv, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})).WithOutputs(store)
	job := &model.Job{
		ScanID: "s1", StageID: "st1", Capability: "traffic_capture",
		Inputs: json.RawMessage(`[{"url":"http://example.com"}]`),
	}
	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, store, "traffic_capture")))
	require.Zero(t, drv.sessions, "no capture window without the enable flag")
	require.Empty(t, crw.roots, "no crawling without the enable flag")
}

// TestTrafficCaptureEnabled drives the executor with the gate on: the crawl
// runs through the session proxy (MITM view + link view both emitted), the
// harvest lands as stage outputs and authoritative endpoint findings.
func TestTrafficCaptureEnabled(t *testing.T) {
	store := mem.New()
	drv := &fakeCaptureDriver{
		proxyURL: "http://127.0.0.1:19999",
		harvest: []capability.CapturedRequest{
			{Method: "GET", URL: "http://example.com/api/v1/x", StatusCode: 200, ContentType: "application/json"},
			{Method: "POST", URL: "http://example.com/api/v1/y", StatusCode: 201},
		},
	}
	crw := &capturingCrawlForCapture{}
	e := exec.TrafficCapture(crw, drv, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})).WithOutputs(store)
	job := &model.Job{
		ScanID: "s1", StageID: "st1", Capability: "traffic_capture",
		Inputs: json.RawMessage(`[{"url":"http://example.com"}]`),
		// The stage Options merge path (traffic_api) or the scan override
		// both end up as the capability gate.
		Policy: json.RawMessage(`{"capability":{"enabled":true,"depth":2}}`),
	}
	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, store, "traffic_capture")))
	// sessions returns to 0 on Close (deferred by the executor); the
	// append-only upstreams log proves the window opened and chained.
	require.Len(t, drv.upstreams, 1, "session must chain onto the guard proxy")
	require.Equal(t, []string{"http://example.com"}, crw.roots)
	require.Equal(t, "http://127.0.0.1:19999", crw.proxy, "crawl must route through the capture window")

	// Stage outputs: link view + both MITM records.
	outs, err := store.ListStageOutputs(context.Background(), "st1", 0, 10)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(outs), 3)
	urls := map[string]model.CrawlRecord{}
	for _, o := range outs {
		var rec model.CrawlRecord
		require.NoError(t, json.Unmarshal(o.Record, &rec))
		urls[rec.Method+" "+rec.URL] = rec
	}
	require.Contains(t, urls, "GET http://example.com/link")
	require.Contains(t, urls, "GET http://example.com/api/v1/x")
	require.Contains(t, urls, "POST http://example.com/api/v1/y")

	// Findings: authoritative endpoints for the MITM view.
	eps, err := store.ListEndpoints(context.Background(), model.EndpointQuery{ProjectID: "p1"})
	require.NoError(t, err)
	byURL := map[string]*model.Endpoint{}
	for _, ep := range eps {
		byURL[ep.Method+" "+ep.URL] = ep
	}
	require.Contains(t, byURL, "GET http://example.com/api/v1/x")
	require.Equal(t, "traffic_capture", byURL["GET http://example.com/api/v1/x"].Source)
	require.Equal(t, "authoritative", byURL["GET http://example.com/api/v1/x"].Confidence)
	require.Equal(t, "application/json", byURL["GET http://example.com/api/v1/x"].ContentType)
	require.Contains(t, byURL, "POST http://example.com/api/v1/y")
}

// TestTrafficCaptureEndToEndSQLite is the full 批次 B integration: a REAL
// proxify capture window + a real httptest origin — the crawl through the
// MITM proxy must produce crawl_records stage outputs and authoritative
// endpoints in SQLite, with the scan attribution preserved.
func TestTrafficCaptureEndToEndSQLite(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cap.db")
	require.NoError(t, storage.Migrate(ctx, dbPath))
	db, err := storage.Connect(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	st := storage.NewStore(db)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "p1", Name: "cap-e2e"}))
	// The merger records observations against (scan, stage) foreign keys —
	// seed the rows a real scan would carry.
	require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{
		ID: "ts1", ProjectID: "p1", Name: "cap", Count: 1, CreatedAt: time.Now(),
	}, nil))
	require.NoError(t, st.CreateScan(ctx, &model.Scan{
		ID: "s1", ProjectID: "p1", TargetSetID: "ts1", Pipeline: "traffic_api",
		Status: model.ScanRunning, CreatedAt: time.Now(),
	}))
	require.NoError(t, st.CreateStage(ctx, &model.Stage{
		ID: "st1", ScanID: "s1", Name: "capture", Capability: "traffic_capture",
		Status: model.StageRunning, CreatedAt: time.Now(),
	}))

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"links":["/a","/b"]}`))
	}))
	t.Cleanup(origin.Close)

	// A crawler that fetches through the session proxy like katana would.
	realCrawler := &proxyCrawler{client: &http.Client{}}
	drv := capture.NewDriver(filepath.Join(t.TempDir(), "ca"), 2, nil)
	e := exec.TrafficCapture(realCrawler, drv, exec.CrawlQuery(policy.ExecutionPolicy{}, policy.CrawlOptions{})).WithOutputs(st)
	job := &model.Job{
		ScanID: "s1", StageID: "st1", Capability: "traffic_capture",
		Inputs: json.RawMessage(`[{"url":"` + origin.URL + `"}]`),
		// Local-loopback origins need the private-range egress gate open
		// (the default guard denies 127.0.0.1; tests mirror the permissive
		// enforcement the scan-side integration tests use).
		Policy: json.RawMessage(`{"capability":{"enabled":true},"enforcement":{"egress":{"deny_private":false,"deny_metadata":true,"allow_cidrs":[],"deny_cidrs":[]}}}`),
	}
	require.NoError(t, e.Execute(ctx, job, sqliteMergerEmit(t, st, "traffic_capture")))

	// Stage outputs: the origin root itself was fetched through MITM.
	outs, err := st.ListStageOutputs(ctx, "st1", 0, 10)
	require.NoError(t, err)
	require.NotEmpty(t, outs)
	var sawOrigin bool
	for _, o := range outs {
		var rec model.CrawlRecord
		require.NoError(t, json.Unmarshal(o.Record, &rec))
		if rec.URL == origin.URL+"/" && rec.StatusCode == 200 {
			sawOrigin = true
		}
	}
	require.True(t, sawOrigin, "MITM view of the origin fetch must be a stage output: %+v", outs)

	// Endpoints in SQLite: authoritative, scan-attributed project.
	eps, err := st.ListEndpoints(ctx, model.EndpointQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.NotEmpty(t, eps)
	for _, ep := range eps {
		require.Equal(t, "traffic_capture", ep.Source)
		require.Equal(t, "authoritative", ep.Confidence)
		require.Equal(t, "p1", ep.ProjectID)
	}
}

// proxyCrawler fetches the root URL through q.Proxy (minimal katana stand-in
// for the integration test).
type proxyCrawler struct{ client *http.Client }

// sqliteMergerEmit mirrors the shared mergerEmit for the SQLite store (the
// shared helper is typed to the mem store).
func sqliteMergerEmit(t *testing.T, st *storage.Store, capabilityName string) model.EmitFunc {
	t.Helper()
	m := merger.New(st, merger.Config{ProjectID: "p1", ScanID: "s1", StageID: "st1", Capability: capabilityName}, nil)
	return func(ctx context.Context, f asset.Finding) error {
		_, err := m.Process(ctx, f)
		return err
	}
}

func (p *proxyCrawler) Crawl(ctx context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	if q.Proxy != "" {
		pu, err := url.Parse(q.Proxy)
		if err != nil {
			return err
		}
		p.client.Transport = &http.Transport{Proxy: http.ProxyURL(pu)}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.Root, nil)
	if err != nil {
		return err
	}
	res, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	return emit(capability.CrawlResult{URL: q.Root, Method: http.MethodGet, StatusCode: res.StatusCode, Source: "fetch"})
}
