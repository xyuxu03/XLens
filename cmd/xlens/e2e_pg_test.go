package main_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	xlmcp "github.com/xyuxu/xlens/internal/mcp"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage"
)

// The M4 integration/E2E tests run against a real PostgreSQL (XLENS_TEST_DSN):
// the persistent queue, scheduler, worker pool, merger, service and REST all
// run in-process against PG, exactly like `xlens serve` minus the real PD
// adapters (fakes keep the test network-free).

func pgDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("XLENS_TEST_DSN")
	if dsn == "" {
		t.Skip("XLENS_TEST_DSN not set; start postgres and set it to run integration tests")
	}
	return dsn
}

// runtime is the fully wired in-process platform on PG.
type runtime struct {
	store *storage.Store
	srv   *httptest.Server
	svc   *service.Services
}

func newRuntime(t *testing.T, token string, execs map[string]model.Executor) *runtime {
	t.Helper()
	dsn := pgDSN(t)
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, dsn))
	pool, err := storage.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	// Isolate: E2E tests share the physical database.
	_, err = pool.Exec(ctx, `TRUNCATE project, target_set, target, scan, scan_stage, job,
		asset, edge, endpoint, observation, scan_event, stage_output, stage_cursor CASCADE`)
	require.NoError(t, err)

	store := storage.NewStore(pool)
	runCtx, stop := context.WithCancel(ctx)
	t.Cleanup(stop)

	q := queue.New(store, queue.WithLeaseTTL(5*time.Second), queue.WithMaxAttempts(2))
	findings := count.NewStageFindings()
	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 30 * time.Millisecond}, nil).
		WithCancels(reg).WithFindings(findings)
	emit := service.NewEmitFactory(store, store, findings, nil)
	wpool := worker.New(q, execs, emit, worker.Config{
		Owner: "it", Slots: map[string]int{"resolve": 4}, PollInterval: 20 * time.Millisecond, LeaseTTL: 5 * time.Second,
	}, nil).WithCancels(reg)
	go func() { _ = sch.Run(runCtx) }()
	go func() { _ = wpool.Run(runCtx) }()

	svc := service.New(store, store, store, planner.New(mapcidr.New()), sch, nil, nil, nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	api.New(svc, nil, token).Mount(router)
	// MCP streamable HTTP on the same server + same auth (M5 parity with serve).
	mcpHandler := xlmcp.HTTPHandler(svc, "test")
	router.Any("/mcp", func(gc *gin.Context) {
		if token != "" {
			h := gc.GetHeader("Authorization")
			if h != "Bearer "+token {
				gc.Header("WWW-Authenticate", "Bearer")
				gc.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
		}
		mcpHandler.ServeHTTP(gc.Writer, gc.Request)
	})
	health := func(gc *gin.Context) {
		gc.JSON(http.StatusOK, gin.H{"status": "ok", "version": "test"})
	}
	router.GET("/health", health)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return &runtime{store: store, srv: srv, svc: svc}
}

func (r *runtime) do(t *testing.T, method, path, body string, headers map[string]string) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = stringReader(body)
	}
	req, err := http.NewRequest(method, r.srv.URL+path, rd)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := r.srv.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, b
}

func stringReader(s string) io.Reader {
	return io.NopCloser(newStrReader(s))
}

type strReader struct {
	s string
	i int
}

func newStrReader(s string) *strReader { return &strReader{s: s} }
func (r *strReader) Read(p []byte) (int, error) {
	if r.i >= len(r.s) {
		return 0, io.EOF
	}
	n := copy(p, r.s[r.i:])
	r.i += n
	return n, nil
}

func fakeResolveExecs() map[string]model.Executor {
	return map[string]model.Executor{
		"resolve": exec.Resolve(&capability.FakeResolver{
			Results: map[string]capability.ResolveResult{
				"it.example.com": {IPs: []string{"203.0.113.7"}, CNAME: "cdn.it.example.net"},
			},
		}, exec.ResolveQuery(policy.ExecutionPolicy{}, policy.DNSOptions{})),
	}
}

// TestScanRestFlowPG drives the whole M4 stack against PostgreSQL: project →
// scan (REST) → scheduler → persistent queue → worker → merger → assets, then
// results/events over REST, with stage findings backfilled.
func TestScanRestFlowPG(t *testing.T) {
	rt := newRuntime(t, "", fakeResolveExecs())
	auth := map[string]string{}

	// Project.
	code, body := rt.do(t, "POST", "/api/v1/projects",
		`{"name":"it-project","scope_domains":["example.com","example.net"]}`, auth)
	require.Equal(t, http.StatusCreated, code, string(body))
	var proj asset.Project
	require.NoError(t, json.Unmarshal(body, &proj))
	require.Equal(t, "it-project", proj.Name)

	// Scan.
	code, body = rt.do(t, "POST", "/api/v1/scans",
		fmt.Sprintf(`{"project_id":%q,"name":"it","pipeline":"dns","preset":"normal","targets":["it.example.com"]}`, proj.ID), auth)
	require.Equal(t, http.StatusCreated, code, string(body))
	var created struct {
		Scan *model.Scan `json:"scan"`
	}
	require.NoError(t, json.Unmarshal(body, &created))
	require.NotEmpty(t, created.Scan.ID)

	// Wait for completion through the real PG queue + worker.
	var scan model.Scan
	require.Eventually(t, func() bool {
		c, b := rt.do(t, "GET", "/api/v1/scans/"+created.Scan.ID, "", auth)
		if c != http.StatusOK {
			return false
		}
		if err := json.Unmarshal(b, &scan); err != nil {
			return false
		}
		return scan.Status.Terminal()
	}, 15*time.Second, 100*time.Millisecond)
	require.Equal(t, model.ScanCompleted, scan.Status, "progress=%+v", scan.Progress)
	require.Greater(t, scan.Progress.Findings, 0, "findings backfilled into scan progress")

	// Stages carry the findings counter value.
	stages, err := rt.store.ListStages(context.Background(), created.Scan.ID)
	require.NoError(t, err)
	require.Len(t, stages, 1)
	require.Greater(t, stages[0].Findings, 0)

	// Scan overview additions (M7 frontend contract):
	// Targets: target set with per-type counts + a page of targets.
	code, body = rt.do(t, "GET", "/api/v1/scans/"+created.Scan.ID+"/targets", "", auth)
	require.Equal(t, http.StatusOK, code)
	var targetsView struct {
		TargetSet *model.TargetSet `json:"target_set"`
		Targets   []*model.Target  `json:"targets"`
	}
	require.NoError(t, json.Unmarshal(body, &targetsView))
	require.Equal(t, 1, targetsView.TargetSet.Count)
	require.Equal(t, map[string]int{"subdomain": 1}, targetsView.TargetSet.ByType)
	require.Len(t, targetsView.Targets, 1)
	require.Equal(t, "it.example.com", targetsView.Targets[0].Value)

	// Summary: distinct per-type asset counts + progress.
	code, body = rt.do(t, "GET", "/api/v1/scans/"+created.Scan.ID+"/summary", "", auth)
	require.Equal(t, http.StatusOK, code)
	var summary struct {
		AssetCounts map[string]int `json:"asset_counts"`
	}
	require.NoError(t, json.Unmarshal(body, &summary))
	require.Greater(t, summary.AssetCounts["subdomain"], 0)
	require.Greater(t, summary.AssetCounts["ip"], 0)

	// Results with a server-side type filter.
	code, body = rt.do(t, "GET", "/api/v1/scans/"+created.Scan.ID+"/results?type=subdomain", "", auth)
	require.Equal(t, http.StatusOK, code)
	var filtered struct {
		Assets []*asset.Asset `json:"assets"`
	}
	require.NoError(t, json.Unmarshal(body, &filtered))
	for _, a := range filtered.Assets {
		require.Equal(t, asset.TypeSubdomain, a.Type)
	}

	// Capabilities meta endpoint.
	code, body = rt.do(t, "GET", "/api/v1/capabilities", "", auth)
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, string(body), "resolve")

	// Project egress editing.
	code, body = rt.do(t, "PATCH", "/api/v1/projects/"+proj.ID+"/egress",
		`{"egress_policy":{"deny_private":true,"deny_metadata":true,"allow_cidrs":["203.0.113.0/24"]}}`, auth)
	require.Equal(t, http.StatusOK, code, string(body))
	require.Contains(t, string(body), "203.0.113.0/24")
	code, _ = rt.do(t, "PATCH", "/api/v1/projects/"+proj.ID+"/egress",
		`{"egress_policy":{"nope":true}}`, auth)
	require.Equal(t, http.StatusUnprocessableEntity, code, "unknown egress key rejected")

	// Results: assets + observations.
	code, body = rt.do(t, "GET", "/api/v1/scans/"+created.Scan.ID+"/results", "", auth)
	require.Equal(t, http.StatusOK, code)
	var results struct {
		Assets []*asset.Asset `json:"assets"`
	}
	require.NoError(t, json.Unmarshal(body, &results))
	values := map[asset.Type]string{}
	for _, a := range results.Assets {
		values[a.Type] = a.Value
	}
	require.Equal(t, "it.example.com", values[asset.TypeSubdomain])
	require.Equal(t, "203.0.113.7", values[asset.TypeIP])
	require.NotEmpty(t, results.Assets[0].SourceScanID)

	// Events.
	code, body = rt.do(t, "GET", "/api/v1/scans/"+created.Scan.ID+"/events?since=0", "", auth)
	require.Equal(t, http.StatusOK, code)
	var events []*model.ScanEvent
	require.NoError(t, json.Unmarshal(body, &events))
	require.NotEmpty(t, events)

	// Assets listing by project + profile query.
	code, body = rt.do(t, "GET", "/api/v1/assets?project_id="+proj.ID+"&type=subdomain", "", auth)
	require.Equal(t, http.StatusOK, code)
	var assets []*asset.Asset
	require.NoError(t, json.Unmarshal(body, &assets))
	subValues := map[string]bool{}
	for _, a := range assets {
		subValues[a.Value] = true
	}
	require.True(t, subValues["it.example.com"], "subdomain asset present")

	code, body = rt.do(t, "GET", "/api/v1/profiles/domain?project_id="+proj.ID+"&root=example.com", "", auth)
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, string(body), "it.example.com")
}

// TestScanEstimateAndScopePG covers the two-phase expansion confirmation and
// entry-level scope enforcement over REST.
func TestScanEstimateAndScopePG(t *testing.T) {
	rt := newRuntime(t, "", fakeResolveExecs())
	auth := map[string]string{}

	code, body := rt.do(t, "POST", "/api/v1/projects",
		`{"name":"scoped","scope_domains":["example.com"]}`, auth)
	require.Equal(t, http.StatusCreated, code, string(body))
	var proj asset.Project
	require.NoError(t, json.Unmarshal(body, &proj))

	// A /8 CIDR exceeds the normal preset expansion budget (1<<20 addresses):
	// 202 + estimate + requires_confirmation, no scan created.
	code, body = rt.do(t, "POST", "/api/v1/scans",
		fmt.Sprintf(`{"project_id":%q,"pipeline":"port_scan","targets":["10.0.0.0/8"]}`, proj.ID), auth)
	require.Equal(t, http.StatusAccepted, code, string(body))
	var estimate struct {
		RequiresConfirmation bool                       `json:"requires_confirmation"`
		Estimate             *planner.ExpansionEstimate `json:"estimate"`
	}
	require.NoError(t, json.Unmarshal(body, &estimate))
	require.True(t, estimate.RequiresConfirmation)
	require.True(t, estimate.Estimate.Exceeds)
	require.Greater(t, estimate.Estimate.Addresses, int64(1<<20))

	// Out-of-scope targets are rejected at the entry point.
	code, body = rt.do(t, "POST", "/api/v1/scans",
		fmt.Sprintf(`{"project_id":%q,"pipeline":"dns","targets":["evil.example.org"]}`, proj.ID), auth)
	require.Equal(t, http.StatusUnprocessableEntity, code, string(body))
	require.Contains(t, string(body), "out of project scope")
}

// TestAPIAuthPG verifies Bearer enforcement when a token is configured.
func TestAPIAuthPG(t *testing.T) {
	rt := newRuntime(t, "secret-token", fakeResolveExecs())
	code, _ := rt.do(t, "GET", "/api/v1/scans", "", nil)
	require.Equal(t, http.StatusUnauthorized, code)
	code, _ = rt.do(t, "GET", "/api/v1/scans", "", map[string]string{"Authorization": "Bearer secret-token"})
	require.Equal(t, http.StatusOK, code)
}
