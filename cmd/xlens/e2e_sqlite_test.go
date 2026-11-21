package main_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/auth"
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
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/storage"
)

// The integration/E2E tests run against the embedded SQLite engine (a fresh
// file per test): the persistent queue, scheduler, worker pool, merger,
// service and REST all run in-process, exactly like `xlens web` minus the
// real PD adapters (fakes keep the test network-free). Always on — no DSN
// gating (ADR 0007).

// runtime is the fully wired in-process platform on embedded SQLite.
type runtime struct {
	store *storage.Store
	srv   *httptest.Server
	svc   *service.Services
}

func newRuntime(t *testing.T, token string, execs map[string]model.Executor) *runtime {
	t.Helper()
	return newRuntimeBuild(t, token, func(_ *storage.Store) map[string]model.Executor { return execs })
}

// newRuntimeBuild builds the runtime with executors that may bind the store
// (WithOutputs: downstream stage materialization needs persisted records).
func newRuntimeBuild(t *testing.T, token string, build func(*storage.Store) map[string]model.Executor) *runtime {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "e2e.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, dbPath))
	db, err := storage.Connect(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	store := storage.NewStore(db)
	runCtx, stop := context.WithCancel(ctx)
	t.Cleanup(stop)

	q := queue.New(store, queue.WithLeaseTTL(5*time.Second), queue.WithMaxAttempts(2))
	findings := count.NewStageFindings()
	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 30 * time.Millisecond}, nil).
		WithCancels(reg).WithFindings(findings)
	emit := contract.NewEmitFactory(store, store, findings, nil)
	execs := build(store)
	caps := make(map[string]struct{}, len(execs))
	for c := range execs {
		caps[c] = struct{}{}
	}
	sch.WithCapabilities(caps)
	wpool := worker.New(q, execs, emit, worker.Config{
		Owner: "it", Slots: map[string]int{"resolve": 4}, PollInterval: 20 * time.Millisecond, LeaseTTL: 5 * time.Second,
	}, nil).WithCancels(reg)
	go func() { _ = sch.Run(runCtx) }()
	go func() { _ = wpool.Run(runCtx) }()

	svc := service.New(store, store, store, planner.New(mapcidr.New()), sch, nil, nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	api.New(svc, nil).Mount(router)
	// MCP streamable HTTP on the same server + same auth (M5 parity with web).
	mcpHandler := xlmcp.HTTPHandler(svc, "test")
	coreHandler := xlmcp.CoreHTTPHandlerWithPolicy(svc, "test", nil)
	mountMCP := func(path string, handler http.Handler) {
		router.Any(path, func(gc *gin.Context) {
			if token != "" {
				h := gc.GetHeader("Authorization")
				if h != "Bearer "+token {
					gc.Header("WWW-Authenticate", "Bearer")
					gc.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
					return
				}
			}
			handler.ServeHTTP(gc.Writer, gc.Request)
		})
	}
	mountMCP("/mcp", mcpHandler)
	mountMCP("/mcp/core", coreHandler)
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
		"generate": exec.Generate(&capability.FakeGenerator{
			Candidates: []string{"brute.it.example.com"},
		}, exec.GeneratorQuery(policy.ExecutionPolicy{}, policy.BruteforceOptions{})),
	}
}

// TestScanRestFlowSQLite drives the whole M4 stack against embedded SQLite: project →
// scan (REST) → scheduler → persistent queue → worker → merger → assets, then
// results/events over REST, with stage findings backfilled.
func TestScanRestFlowSQLite(t *testing.T) {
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

	// Wait for completion through the real persistent queue + worker.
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

// TestScanEstimateAndScopeSQLite covers the two-phase expansion confirmation and
// entry-level scope enforcement over REST.
func TestScanEstimateAndScopeSQLite(t *testing.T) {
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

// TestAPIAuthSQLite verifies Bearer enforcement when the account system is
// configured (REST accepts console JWTs only).
func TestAPIAuthSQLite(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "apiauth.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, dbPath))
	db, err := storage.Connect(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := storage.NewStore(db)

	tm, err := auth.NewTokenManager([]byte("apiauth-secret-0123456789abcdef01"), time.Hour, 24*time.Hour)
	require.NoError(t, err)
	authSvc := auth.NewService(store, tm, nil)
	svc := service.New(store, store, store, planner.New(mapcidr.New()), nil, nil, nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	api.New(svc, authSvc).Mount(router)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	do := func(auth string) int {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/scans", nil)
		require.NoError(t, err)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}

	// No credential / garbage credential → 401.
	require.Equal(t, http.StatusUnauthorized, do(""))
	require.Equal(t, http.StatusUnauthorized, do("Bearer secret-token"))

	// Console JWT passes: register the first account and use its session.
	sess, err := authSvc.Register(ctx, "admin", "Admin12345")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, do("Bearer "+sess.Token))
}

// TestAuthRegisterBootstrap drives the P5 first-boot flow (ADR 0007 §6):
// setup-status → register (first account atomically becomes system_admin,
// later ones viewer) → login → user management gated to system_admin with
// hard protections against demotion/disable.
func TestAuthRegisterBootstrap(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "auth.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, dbPath))
	db, err := storage.Connect(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := storage.NewStore(db)

	tm, err := auth.NewTokenManager([]byte("e2e-secret-0123456789abcdef0123456789"), time.Hour, 24*time.Hour)
	require.NoError(t, err)
	authSvc := auth.NewService(store, tm, nil)
	svc := service.New(store, store, store, planner.New(mapcidr.New()), nil, nil, nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	api.New(svc, authSvc).Mount(router)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	do := func(method, path, body, token string) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = stringReader(body)
		}
		req, err := http.NewRequest(method, srv.URL+path, rd)
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp.StatusCode, string(b)
	}

	// Fresh install: uninitialized; login rejected before any account exists.
	code, body := do("GET", "/api/v1/auth/setup-status", "", "")
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, body, `"initialized":false`)
	code, _ = do("POST", "/api/v1/auth/login", `{"userName":"root","password":"password123"}`, "")
	require.Equal(t, http.StatusServiceUnavailable, code)

	// First registration: system_admin + session.
	code, body = do("POST", "/api/v1/auth/register", `{"userName":"root","password":"password123"}`, "")
	require.Equal(t, http.StatusOK, code, body)
	var rootSess struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &rootSess))
	require.NotEmpty(t, rootSess.Token)

	code, body = do("GET", "/api/v1/auth/getUserInfo", "", rootSess.Token)
	require.Equal(t, http.StatusOK, code, body)
	var rootInfo struct {
		UserID string   `json:"userId"`
		Roles  []string `json:"roles"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &rootInfo))
	require.NotEmpty(t, rootInfo.UserID)
	require.Contains(t, rootInfo.Roles, "system_admin")

	_, body = do("GET", "/api/v1/auth/setup-status", "", "")
	require.Contains(t, body, `"initialized":true`)

	// Registration closes after bootstrap: further accounts are created by
	// the system_admin (product polish 2026-09).
	code, body = do("POST", "/api/v1/auth/register", `{"userName":"alice","password":"password123"}`, "")
	require.Equal(t, http.StatusForbidden, code, body)
	require.Contains(t, body, "registration is closed")

	// system_admin creates a viewer account; the viewer logs in normally.
	code, body = do("POST", "/api/v1/users", `{"username":"alice","password":"password123","role":"viewer"}`, rootSess.Token)
	require.Equal(t, http.StatusCreated, code, body)
	code, body = do("POST", "/api/v1/auth/login", `{"userName":"alice","password":"password123"}`, "")
	require.Equal(t, http.StatusOK, code, body)
	var aliceSess struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &aliceSess))
	_, body = do("GET", "/api/v1/auth/getUserInfo", "", aliceSess.Token)
	require.Contains(t, body, "viewer")

	// User management is system_admin-only: viewer is rejected.
	code, _ = do("GET", "/api/v1/users", "", aliceSess.Token)
	require.Equal(t, http.StatusForbidden, code)

	// system_admin creates an admin; the admin can log in but not manage
	// users.
	code, body = do("POST", "/api/v1/users", `{"username":"bob","password":"password123","role":"admin"}`, rootSess.Token)
	require.Equal(t, http.StatusCreated, code, body)
	var bob struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &bob))
	require.NotEmpty(t, bob.ID)

	code, body = do("POST", "/api/v1/auth/login", `{"userName":"bob","password":"password123"}`, "")
	require.Equal(t, http.StatusOK, code, body)
	var bobSess struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &bobSess))
	code, _ = do("GET", "/api/v1/users", "", bobSess.Token)
	require.Equal(t, http.StatusForbidden, code)

	// system_admin lists and manages accounts.
	code, body = do("GET", "/api/v1/users", "", rootSess.Token)
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, body, "bob")

	// Hard protections: the system_admin account cannot be demoted or
	// disabled, even by itself.
	code, _ = do("PATCH", "/api/v1/users/"+rootInfo.UserID, `{"role":"admin"}`, rootSess.Token)
	require.Equal(t, http.StatusForbidden, code)
	code, _ = do("PATCH", "/api/v1/users/"+rootInfo.UserID, `{"disabled":true}`, rootSess.Token)
	require.Equal(t, http.StatusForbidden, code)

	// Regular accounts are freely demotable.
	code, _ = do("PATCH", "/api/v1/users/"+bob.ID, `{"role":"viewer"}`, rootSess.Token)
	require.Equal(t, http.StatusOK, code)
}

// TestMCPTokenConsoleFlow drives the console MCP flow end to end: an admin
// issues a token, the token authenticates /mcp, revoking it kills access, and
// the service on/off switch short-circuits the endpoint.
func TestMCPTokenConsoleFlow(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mcptok.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, dbPath))
	db, err := storage.Connect(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := storage.NewStore(db)

	tm, err := auth.NewTokenManager([]byte("e2e-secret-0123456789abcdef0123456789"), time.Hour, 24*time.Hour)
	require.NoError(t, err)
	authSvc := auth.NewService(store, tm, nil)
	mcpTokens := auth.NewMCPTokenService(store)
	svc := service.New(store, store, store, planner.New(mapcidr.New()), nil, nil, nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	api.New(svc, authSvc).WithMCPTokens(mcpTokens).Mount(router)
	mcpHandler := xlmcp.HTTPHandler(svc, "test")
	router.Any("/mcp", func(gc *gin.Context) {
		if !mcpTokens.Enabled() {
			gc.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "MCP service is disabled"})
			return
		}
		if !auth.MCPAuthorized(gc.GetHeader("Authorization"), authSvc, mcpTokens) {
			gc.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		mcpHandler.ServeHTTP(gc.Writer, gc.Request)
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	do := func(method, path, body, token string) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = stringReader(body)
		}
		req, err := http.NewRequest(method, srv.URL+path, rd)
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp.StatusCode, string(b)
	}

	// Bootstrap the system_admin and log in.
	code, body := do("POST", "/api/v1/auth/register", `{"userName":"root","password":"Passw0rd.123"}`, "")
	require.Equal(t, http.StatusOK, code, body)
	var sess struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &sess))

	// Config: enabled by default, token store wired.
	code, body = do("GET", "/api/v1/mcp/config", "", sess.Token)
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, body, `"enabled":true`)
	require.Contains(t, body, `"token_store":true`)

	// Issue a token; the plaintext is returned exactly once.
	code, body = do("POST", "/api/v1/mcp/token", `{"name":"opencode"}`, sess.Token)
	require.Equal(t, http.StatusCreated, code, body)
	var created struct {
		Token          string `json:"token"`
		URL            string `json:"url"`
		OpencodeConfig string `json:"opencode_config"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &created))
	require.NotEmpty(t, created.Token)
	require.True(t, strings.HasPrefix(created.Token, "xlens_"))
	require.Contains(t, created.OpencodeConfig, created.Token)

	// Listing never leaks the plaintext.
	code, body = do("GET", "/api/v1/mcp/tokens", "", sess.Token)
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, body, "opencode")
	require.NotContains(t, body, created.Token)

	// The issued token authenticates /mcp (initialize handshake).
	code, _ = do("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, created.Token)
	require.NotEqual(t, http.StatusUnauthorized, code, "console token must pass the gate")

	// A garbage token does not.
	code, _ = do("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, "xlens_deadbeef")
	require.Equal(t, http.StatusUnauthorized, code)

	// Revoke → the token stops working.
	var list []struct {
		ID string `json:"id"`
	}
	_, body = do("GET", "/api/v1/mcp/tokens", "", sess.Token)
	require.NoError(t, json.Unmarshal([]byte(body), &list))
	require.Len(t, list, 1)
	code, _ = do("DELETE", "/api/v1/mcp/token/"+list[0].ID, "", sess.Token)
	require.Equal(t, http.StatusOK, code)
	code, _ = do("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, created.Token)
	require.Equal(t, http.StatusUnauthorized, code)

	// Disable the service entirely → even a valid JWT is refused.
	code, _ = do("POST", "/api/v1/mcp/config", `{"enabled":false}`, sess.Token)
	require.Equal(t, http.StatusOK, code)
	code, _ = do("POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`, sess.Token)
	require.Equal(t, http.StatusServiceUnavailable, code)

	// Non-admin (viewer) cannot issue tokens.
	do("POST", "/api/v1/users", `{"username":"alice","password":"Passw0rd.123","role":"viewer"}`, sess.Token)
	_, body = do("POST", "/api/v1/auth/login", `{"userName":"alice","password":"Passw0rd.123"}`, "")
	var aliceSess struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &aliceSess))
	code, _ = do("POST", "/api/v1/mcp/token", `{"name":"x"}`, aliceSess.Token)
	require.Equal(t, http.StatusForbidden, code)
}

// ---------------------------------------------------------------------------
// Discovery strategies (ADR 0009)
// ---------------------------------------------------------------------------

// Input-aware fakes: the whole point is exercising the event-driven chain
// (subdomain → resolve → http → tls SAN feedback → resolve r2 → crawl/api).

type recordingProber struct {
	alive map[string]bool // host → web-alive
	seen  map[string]bool // probed hosts
}

func (p *recordingProber) Probe(_ context.Context, q capability.ProbeQuery, emit func(capability.ProbeResult) error) error {
	for _, u := range q.Targets {
		host := hostOf(u)
		if host == "" || !p.alive[host] {
			continue
		}
		p.seen[host] = true
		if err := emit(capability.ProbeResult{
			Input: u, URL: u, Host: host, Scheme: "https", StatusCode: 200, Technologies: []string{"nginx"},
		}); err != nil {
			return err
		}
	}
	return nil
}

type sanInspector struct {
	sans map[string][]string // host → SAN entries
}

func (s *sanInspector) Inspect(_ context.Context, q capability.TLSQuery, emit func(capability.TLSResult) error) error {
	for _, h := range q.Hosts {
		host, _, _ := strings.Cut(h, ":")
		if sans, ok := s.sans[host]; ok {
			if err := emit(capability.TLSResult{Host: host, Port: "443", CN: host, SANs: sans,
				FingerprintSHA256: fmt.Sprintf("%064x", sha256.Sum256([]byte(host)))}); err != nil {
				return err
			}
		}
	}
	return nil
}

type rootCrawler struct{}

func (rootCrawler) Crawl(_ context.Context, q capability.CrawlQuery, emit func(capability.CrawlResult) error) error {
	for _, u := range []string{q.Root, q.Root + "/api/v1/users"} {
		if err := emit(capability.CrawlResult{URL: u, Method: "GET", Tag: "html"}); err != nil {
			return err
		}
	}
	return nil
}

type recordExtractor struct{}

func (recordExtractor) Extract(_ context.Context, q capability.ExtractQuery, emit func(capability.ExtractCandidate) error, _ func(capability.SecretResult) error, _ func(capability.DomainResult) error) error {
	for _, r := range q.Records {
		if !strings.Contains(r.URL, "/api/") {
			continue
		}
		if err := emit(capability.ExtractCandidate{Method: r.Method, URL: r.URL, Source: "katana", Confidence: "candidate", From: r.URL}); err != nil {
			return err
		}
	}
	return nil
}

func hostOf(u string) string {
	h := u
	if i := strings.Index(h, "://"); i >= 0 {
		h = h[i+3:]
	}
	if i := strings.Index(h, ":"); i >= 0 {
		h = h[:i]
	}
	if i := strings.Index(h, "/"); i >= 0 {
		h = h[:i]
	}
	return h
}

// TestDiscoveryWebStrategyChain drives the fixed web recipe end to end with
// input-aware fakes: subdomain → resolve → direct HTTP probe (no port scan) →
// TLS → one SAN resolve/probe expansion → crawl → API extract.
func TestDiscoveryWebStrategyChain(t *testing.T) {
	rt := newRuntimeBuild(t, "", func(store *storage.Store) map[string]model.Executor {
		base := policy.ExecutionPolicy{}
		prober := &recordingProber{alive: map[string]bool{"sub.example.com": true}, seen: map[string]bool{}}
		return map[string]model.Executor{
			"subdomain": exec.Subdomain(&capability.FakeSubdomainEnumerator{
				Results: []capability.Subdomain{{Host: "sub.example.com", Source: "fake"}},
			}, exec.SubdomainQuery(base, policy.SubdomainOptions{})).WithOutputs(store),
			"generate": exec.Generate(&capability.FakeGenerator{
				Candidates: []string{"brute.example.com"},
			}, exec.GeneratorQuery(base, policy.BruteforceOptions{})).WithOutputs(store),
			"resolve": exec.Resolve(&capability.FakeResolver{Results: map[string]capability.ResolveResult{
				"sub.example.com":   {IPs: []string{"203.0.113.5"}},
				"newdomain.com":     {IPs: []string{"203.0.113.99"}},
				"brute.example.com": {IPs: []string{"203.0.113.77"}},
			}}, exec.ResolveQuery(base, policy.DNSOptions{})).WithOutputs(store),
			"http_probe": exec.HTTP(prober, exec.HTTPQuery(base, policy.HTTPOptions{})).WithOutputs(store),
			"tls_inspect": exec.TLS(&sanInspector{sans: map[string][]string{
				"sub.example.com": {"newdomain.com"},
			}}, exec.TLSQuery(base, policy.TLSOptions{})).WithOutputs(store),
			"crawl":       exec.Crawl(rootCrawler{}, exec.CrawlQuery(base, policy.CrawlOptions{})).WithOutputs(store),
			"api_extract": exec.APIExtract(recordExtractor{}, exec.ExtractQuery(base, policy.ExtractOptions{})).WithOutputs(store),
		}
	})
	auth := map[string]string{}

	// Project covering both the seed domain and the SAN-discovered domain.
	code, body := rt.do(t, "POST", "/api/v1/projects",
		`{"name":"discovery-e2e","scope_domains":["example.com","newdomain.com"]}`, auth)
	require.Equal(t, http.StatusCreated, code, body)
	var proj asset.Project
	require.NoError(t, json.Unmarshal([]byte(body), &proj))

	// Strategy listing is exposed over REST.
	code, body = rt.do(t, "GET", "/api/v1/strategies", "", auth)
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, string(body), `"name":"web"`)

	// Start the discovery run.
	code, body = rt.do(t, "POST", "/api/v1/discoveries",
		fmt.Sprintf(`{"project_id":%q,"name":"web-chain","strategy":"web","targets":["example.com"]}`, proj.ID), auth)
	require.Equal(t, http.StatusCreated, code, body)
	var created struct {
		Scan *model.Scan `json:"scan"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &created))
	require.NotNil(t, created.Scan)
	require.Equal(t, "web", created.Scan.Pipeline, "the scan records the strategy name")
	require.Equal(t, model.ExecutionRecipe, created.Scan.ExecutionMode)
	require.GreaterOrEqual(t, created.Scan.Seq, 1, "display sequence assigned")

	// Wait for completion (feedback rounds need a few scheduler passes).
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
	}, 20*time.Second, 100*time.Millisecond)
	require.Equal(t, model.ScanCompleted, scan.Status, "progress=%+v", scan.Progress)

	// No port_scan stage: the web strategy probes common web ports directly.
	stages, err := rt.store.ListStages(context.Background(), scan.ID)
	require.NoError(t, err)
	caps := map[string]bool{}
	for _, st := range stages {
		caps[st.Capability] = true
	}
	require.False(t, caps["port_scan"], "web strategy must not port-scan")
	require.True(t, caps["http_probe"] && caps["tls_inspect"] && caps["crawl"], "chain stages present: %v", caps)

	// The explicit SAN phase resolved the new name without re-opening an
	// earlier stage. Every phase starts only after its predecessor finished.
	var events []model.ScanEvent
	require.Eventually(t, func() bool {
		c, b := rt.do(t, "GET", "/api/v1/scans/"+scan.ID+"/events?limit=500", "", auth)
		if c != http.StatusOK {
			return false
		}
		return json.Unmarshal(b, &events) == nil
	}, 5*time.Second, 100*time.Millisecond)
	var phaseOrder []string
	discovered := map[string]bool{}
	for _, ev := range events {
		require.NotEqual(t, "stage_feedback", ev.Type, "fixed recipes must not use feedback rounds")
		if ev.Type == "stage_started" {
			if s, ok := ev.Payload["stage"].(string); ok {
				phaseOrder = append(phaseOrder, s)
			}
		}
		if ev.Type == "asset_discovered" {
			if v, ok := ev.Payload["value"].(string); ok {
				discovered[v] = true
			}
		}
	}
	require.Equal(t, []string{"subdomain", "brute", "resolve", "http", "tls", "san_resolve", "san_http", "crawl", "api"}, phaseOrder)

	// Assets: the SAN domain's IP proves the bounded expansion resolved it.
	code, body = rt.do(t, "GET", "/api/v1/assets?project_id="+proj.ID+"&limit=100", "", auth)
	require.Equal(t, http.StatusOK, code, body)
	var assets []asset.Asset
	require.NoError(t, json.Unmarshal([]byte(body), &assets))
	values := map[string]bool{}
	for _, a := range assets {
		values[a.Value] = true
	}
	require.True(t, values["sub.example.com"], "subdomain asset: %v", values)
	require.True(t, values["203.0.113.5"], "resolved IP")
	require.True(t, values["203.0.113.99"], "SAN-discovered domain resolved (feedback round)")
	require.True(t, values["brute.example.com"], "active bruteforce candidate resolved into an asset (P2)")
	require.True(t, values["203.0.113.77"], "bruteforce candidate IP")
	require.True(t, discovered["203.0.113.99"], "asset_discovered event for the feedback finding")

	// Endpoints from the crawl → api chain.
	code, body = rt.do(t, "GET", "/api/v1/endpoints?project_id="+proj.ID+"&limit=50", "", auth)
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, string(body), "/api/v1/users", "api extraction produced the endpoint")

	// Discovery listing surfaces the run.
	code, body = rt.do(t, "GET", "/api/v1/discoveries?project_id="+proj.ID, "", auth)
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, string(body), `"pipeline":"web"`)
}

// vulnFake captures the nuclei tag selection and emits one finding.
type vulnFake struct {
	gotTags []string
	gotURLs []string
}

func (v *vulnFake) Scan(_ context.Context, q capability.VulnScanQuery, emit func(capability.VulnResult) error) error {
	v.gotTags = q.Tags
	v.gotURLs = append(v.gotURLs, q.Targets...)
	for _, t := range q.Targets {
		if err := emit(capability.VulnResult{
			TemplateID: "unauth-example", Name: "Example Unauthenticated Panel",
			Severity: "high", Tags: []string{"unauth"}, Host: hostOf(t), MatchedAt: t, Type: "http",
		}); err != nil {
			return err
		}
	}
	return nil
}

// TestDiscoveryVulnStrategy: the vuln strategy runs nuclei (fake) on live web
// assets with the curated tag presets riding the job's capability options
// (D3); params.tags overrides the presets.
func TestDiscoveryVulnStrategy(t *testing.T) {
	// WAF catch-all probe is off in tests (no real DNS for sub.example.com;
	// the probe would stall on resolution and time the test out).
	t.Setenv("XLENS_WAF_PROBE", "off")
	vf := &vulnFake{}
	rt := newRuntimeBuild(t, "", func(store *storage.Store) map[string]model.Executor {
		base := policy.ExecutionPolicy{}
		return map[string]model.Executor{
			"subdomain": exec.Subdomain(&capability.FakeSubdomainEnumerator{
				Results: []capability.Subdomain{{Host: "sub.example.com", Source: "fake"}},
			}, exec.SubdomainQuery(base, policy.SubdomainOptions{})).WithOutputs(store),
			"generate": exec.Generate(&capability.FakeGenerator{
				Candidates: []string{"brute.example.com"},
			}, exec.GeneratorQuery(base, policy.BruteforceOptions{})).WithOutputs(store),
			"resolve": exec.Resolve(&capability.FakeResolver{Results: map[string]capability.ResolveResult{
				"sub.example.com": {IPs: []string{"203.0.113.5"}},
			}}, exec.ResolveQuery(base, policy.DNSOptions{})).WithOutputs(store),
			"http_probe":  exec.HTTP(&recordingProber{alive: map[string]bool{"sub.example.com": true}, seen: map[string]bool{}}, exec.HTTPQuery(base, policy.HTTPOptions{})).WithOutputs(store),
			"tls_inspect": exec.TLS(&sanInspector{sans: map[string][]string{}}, exec.TLSQuery(base, policy.TLSOptions{})).WithOutputs(store),
			"vuln_scan":   exec.VulnScan(vf, exec.VulnScanQuery(policy.ExecutionPolicy{}, policy.VulnOptions{})).WithOutputs(store),
		}
	})
	auth := map[string]string{}
	code, body := rt.do(t, "POST", "/api/v1/projects",
		`{"name":"vuln-e2e","scope_domains":["example.com"]}`, auth)
	require.Equal(t, http.StatusCreated, code, body)
	var proj asset.Project
	require.NoError(t, json.Unmarshal([]byte(body), &proj))

	// Custom tags override the curated presets.
	req := fmt.Sprintf(`{"project_id":%q,"strategy":"vuln","targets":["example.com"],"params":{"tags":["cve","rce"]}}`, proj.ID)
	code, body = rt.do(t, "POST", "/api/v1/discoveries", req, auth)
	require.Equal(t, http.StatusCreated, code, body)
	var created struct {
		Scan *model.Scan `json:"scan"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &created))
	require.Equal(t, "vuln", created.Scan.Pipeline)

	var scan model.Scan
	require.Eventually(t, func() bool {
		c, b := rt.do(t, "GET", "/api/v1/scans/"+created.Scan.ID, "", auth)
		if c != http.StatusOK {
			return false
		}
		return json.Unmarshal(b, &scan) == nil && scan.Status.Terminal()
	}, 20*time.Second, 100*time.Millisecond)
	require.Equal(t, model.ScanCompleted, scan.Status)

	// The tag selection reached the scanner via the job capability snapshot.
	require.Equal(t, []string{"cve", "rce"}, vf.gotTags, "params.tags must override presets")
	require.NotEmpty(t, vf.gotURLs, "the vuln stage must have received live web targets")

	// The finding became a vulnerability asset.
	code, body = rt.do(t, "GET", "/api/v1/assets?project_id="+proj.ID+"&type=vulnerability&limit=10", "", auth)
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, string(body), "unauth-example", "vulnerability asset from the fake finding")
}
