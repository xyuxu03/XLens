package main_test

import (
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
	"github.com/xyuxu/xlens/internal/core/asset"
	xlmcp "github.com/xyuxu/xlens/internal/mcp"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage"
)

// TestAuditFixesSQLite covers the P1 audit fixes end to end:
//   - lifecycle mismatches map to HTTP 409 (was 500): pausing a completed scan
//   - strict override decode: a typo'd key fails with 422 instead of being
//     silently swallowed
//   - profile handlers require their subject parameter (422)
func TestAuditFixesSQLite(t *testing.T) {
	rt := newRuntime(t, "secret-token", fakeResolveExecs())
	authHeader := map[string]string{"Authorization": "Bearer secret-token"}

	// Project + scan.
	code, body := rt.do(t, "POST", "/api/v1/projects", `{"name":"audit","scope_domains":["example.com"]}`, authHeader)
	require.Equal(t, http.StatusCreated, code, string(body))
	var proj struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &proj))

	code, body = rt.do(t, "POST", "/api/v1/scans",
		fmt.Sprintf(`{"project_id":%q,"pipeline":"dns","preset":"normal","targets":["it.example.com"]}`, proj.ID), authHeader)
	require.Equal(t, http.StatusCreated, code, string(body))
	var created struct {
		Scan *model.Scan `json:"scan"`
	}
	require.NoError(t, json.Unmarshal(body, &created))
	require.NotEmpty(t, created.Scan.ID)

	// Wait for terminal.
	require.Eventually(t, func() bool {
		c, b := rt.do(t, "GET", "/api/v1/scans/"+created.Scan.ID, "", authHeader)
		var s model.Scan
		return c == http.StatusOK && json.Unmarshal(b, &s) == nil && s.Status.Terminal()
	}, 15*time.Second, 100*time.Millisecond)

	// Pausing a completed scan is a 409 conflict, not a 500 (audit P1-1).
	code, body = rt.do(t, "POST", "/api/v1/scans/"+created.Scan.ID+"/pause", `{"mode":"graceful"}`, authHeader)
	require.Equal(t, http.StatusConflict, code, string(body))

	// A misspelled override (missing the "capability" layer) is rejected,
	// not silently ignored (audit P1-4).
	code, body = rt.do(t, "POST", "/api/v1/scans",
		fmt.Sprintf(`{"project_id":%q,"pipeline":"dns","preset":"normal","targets":["it.example.com"],"override":{"http":{"tech_detect":true}}}`, proj.ID), authHeader)
	require.Equal(t, http.StatusUnprocessableEntity, code, string(body))

	// The correct shape still works and carries the option into the snapshot.
	code, body = rt.do(t, "POST", "/api/v1/scans",
		fmt.Sprintf(`{"project_id":%q,"pipeline":"dns","preset":"normal","targets":["it.example.com"],"override":{"capability":{"dns":{"cdn_check":true}}}}`, proj.ID), authHeader)
	require.Equal(t, http.StatusCreated, code, string(body))

	// Profiles require their subject parameter (audit P1-6).
	code, _ = rt.do(t, "GET", "/api/v1/profiles/domain?project_id="+proj.ID, "", authHeader)
	require.Equal(t, http.StatusUnprocessableEntity, code)
	code, _ = rt.do(t, "GET", "/api/v1/profiles/domain?project_id="+proj.ID+"&root=example.com", "", authHeader)
	require.Equal(t, http.StatusOK, code)

	// Multi-type asset filter (comma separated, project-detail tabs) merges
	// subdomain + ip into one paginated list.
	code, body = rt.do(t, "GET", "/api/v1/assets?project_id="+proj.ID+"&type=subdomain,ip&limit=50", "", authHeader)
	require.Equal(t, http.StatusOK, code)
	var assets []asset.Asset
	require.NoError(t, json.Unmarshal(body, &assets))
	kinds := map[string]bool{}
	for _, a := range assets {
		kinds[string(a.Type)] = true
	}
	require.True(t, kinds["subdomain"] && kinds["ip"], "merged types: %v", kinds)

	// Capabilities payload reports the platform proxy status.
	code, body = rt.do(t, "GET", "/api/v1/capabilities", "", authHeader)
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, string(body), `"proxy_configured":false`, "no proxy wired in this runtime")
}

// TestMCPTokenAndJWTAuthSQLite verifies the MCP gate accepts console JWTs
// alongside the static master token (audit P1-3, "同一 Bearer").
func TestMCPTokenAndJWTAuthSQLite(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "mcpauth.db")
	ctx := t.Context()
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
	mcpHandler := xlmcp.HTTPHandler(svc, "test")
	router.Any("/mcp", func(gc *gin.Context) {
		if !auth.MCPAuthorized(gc.GetHeader("Authorization"), "master-token", authSvc, nil) {
			gc.Header("WWW-Authenticate", "Bearer")
			gc.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		mcpHandler.ServeHTTP(gc.Writer, gc.Request)
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	probe := func(token string) int {
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/mcp", stringReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}

	// no credential / wrong token → 401
	require.Equal(t, http.StatusUnauthorized, probe(""))
	require.Equal(t, http.StatusUnauthorized, probe("wrong-token"))

	// static master token passes
	require.NotEqual(t, http.StatusUnauthorized, probe("master-token"))

	// console JWT passes: register the first account and use its session token
	sess, err := authSvc.Register(ctx, "admin", "Admin12345")
	require.NoError(t, err)
	require.NotEqual(t, http.StatusUnauthorized, probe(sess.Token))

	// garbage JWT is still rejected
	require.Equal(t, http.StatusUnauthorized, probe("eyJhbGciOiJub25lIn0.garbage.sig"))
}
