package main_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
	"github.com/xyuxu/xlens/internal/storage"
)

// The integration/E2E tests run against the embedded SQLite engine (a fresh
// file per test): the persistent queue, scheduler, worker pool, merger,
// service and REST all run in-process, exactly like `xlens serve` minus the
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
	emit := service.NewEmitFactory(store, store, findings, nil)
	wpool := worker.New(q, execs, emit, worker.Config{
		Owner: "it", Slots: map[string]int{"resolve": 4}, PollInterval: 20 * time.Millisecond, LeaseTTL: 5 * time.Second,
	}, nil).WithCancels(reg)
	go func() { _ = sch.Run(runCtx) }()
	go func() { _ = wpool.Run(runCtx) }()

	svc := service.New(store, store, store, planner.New(mapcidr.New()), sch, nil, nil, "", nil)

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

// TestAPIAuthSQLite verifies Bearer enforcement when a token is configured.
func TestAPIAuthSQLite(t *testing.T) {
	rt := newRuntime(t, "secret-token", fakeResolveExecs())
	code, _ := rt.do(t, "GET", "/api/v1/scans", "", nil)
	require.Equal(t, http.StatusUnauthorized, code)
	code, _ = rt.do(t, "GET", "/api/v1/scans", "", map[string]string{"Authorization": "Bearer secret-token"})
	require.Equal(t, http.StatusOK, code)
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
	svc := service.New(store, store, store, planner.New(mapcidr.New()), nil, nil, nil, "", nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	api.New(svc, authSvc, "master-token").Mount(router)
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
	require.Contains(t, rootInfo.Roles, "R_SUPER")

	_, body = do("GET", "/api/v1/auth/setup-status", "", "")
	require.Contains(t, body, `"initialized":true`)

	// Second registration: viewer.
	code, body = do("POST", "/api/v1/auth/register", `{"userName":"alice","password":"password123"}`, "")
	require.Equal(t, http.StatusOK, code, body)
	var aliceSess struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &aliceSess))
	_, body = do("GET", "/api/v1/auth/getUserInfo", "", aliceSess.Token)
	require.Contains(t, body, "R_USER")

	// Validation: duplicate username 409, weak password 422.
	code, _ = do("POST", "/api/v1/auth/register", `{"userName":"root","password":"password1234"}`, "")
	require.Equal(t, http.StatusConflict, code)
	code, _ = do("POST", "/api/v1/auth/register", `{"userName":"bob","password":"short"}`, "")
	require.Equal(t, http.StatusUnprocessableEntity, code)

	// User management is system_admin-only: viewer and the master token
	// (agent credential) are both rejected.
	code, _ = do("GET", "/api/v1/users", "", aliceSess.Token)
	require.Equal(t, http.StatusForbidden, code)
	code, _ = do("GET", "/api/v1/users", "", "master-token")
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
