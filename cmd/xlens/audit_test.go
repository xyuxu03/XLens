package main_test

import (
	"encoding/json"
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
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/notify"
	"github.com/xyuxu/xlens/internal/storage"
)

// TestAuditLogSQLite guards the 批次 5 audit trail end to end: login
// success/failure, user creation, MCP token issuance, scope updates (service
// level, actor propagated from the request context), deletions and channel
// CRUD all leave records; the read surface is system_admin-only and filterable.
func TestAuditLogSQLite(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "audit.db")
	ctx := t.Context()
	require.NoError(t, storage.Migrate(ctx, dbPath))
	db, err := storage.Connect(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := storage.NewStore(db)

	tm, err := auth.NewTokenManager([]byte("audit-secret-0123456789abcdef001"), time.Hour, 24*time.Hour)
	require.NoError(t, err)
	authSvc := auth.NewService(store, tm, nil)
	svc := service.New(store, store, store, planner.New(mapcidr.New()), nil, nil, nil)
	// Channels CRUD records audit entries too; wire the notification service
	// (main does this post-New when the store supports NotifyStore).
	svc.Notifications = notify.NewNotificationService(store, store, svc.Scans, "", nil).WithAudit(svc.Audit)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	mcpTokens := auth.NewMCPTokenService(store)
	api.New(svc, authSvc).WithMCPTokens(mcpTokens).Mount(router)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	do := func(method, path, token, body string) (int, []byte) {
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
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
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp.StatusCode, raw
	}

	// Bootstrap: first account via the HTTP register endpoint (open group).
	code, body := do("POST", "/api/v1/auth/register", "", `{"userName":"root","password":"Root12345"}`)
	require.Equal(t, http.StatusOK, code, string(body))
	var sess map[string]any
	require.NoError(t, json.Unmarshal(body, &sess))
	adminTok, _ := sess["token"].(string)
	require.NotEmpty(t, adminTok)

	// Failed login (wrong password) — recorded with the attempted username.
	code, _ = do("POST", "/api/v1/auth/login", "", `{"userName":"root","password":"wrong"}`)
	require.Equal(t, http.StatusUnauthorized, code)
	// Successful login.
	code, body = do("POST", "/api/v1/auth/login", "", `{"userName":"root","password":"Root12345"}`)
	require.Equal(t, http.StatusOK, code, string(body))
	require.NoError(t, json.Unmarshal(body, &sess))
	adminTok, _ = sess["token"].(string)
	require.NotEmpty(t, adminTok)

	// Viewer account for the authorization check.
	code, _ = do("POST", "/api/v1/users", adminTok, `{"username":"viewer","password":"Viewer12345","role":"viewer"}`)
	require.Equal(t, http.StatusCreated, code)
	code, body = do("POST", "/api/v1/auth/login", "", `{"userName":"viewer","password":"Viewer12345"}`)
	require.Equal(t, http.StatusOK, code, string(body))
	require.NoError(t, json.Unmarshal(body, &sess))
	viewerTok, _ := sess["token"].(string)
	require.NotEmpty(t, viewerTok)

	// Project + scope change (service-level record, actor from the request
	// context must be "root" — the JWT user, not "system").
	code, body = do("POST", "/api/v1/projects", adminTok, `{"name":"audited"}`)
	require.Equal(t, http.StatusCreated, code, string(body))
	var proj struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(body, &proj))
	code, body = do("PATCH", "/api/v1/projects/"+proj.ID+"/scope", adminTok, `{"scope_domains":["example.com"]}`)
	require.Equal(t, http.StatusOK, code, string(body))

	// A terminal scan deleted through the REST endpoint.
	now := time.Now()
	require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{
		ID: "ts-audit", ProjectID: proj.ID, Name: "audit", Count: 1, CreatedAt: now,
	}, []*model.Target{{TargetSetID: "ts-audit", Type: "domain", Value: "example.com"}}))
	require.NoError(t, store.CreateScan(ctx, &model.Scan{
		ID: "sc-audit", ProjectID: proj.ID, TargetSetID: "ts-audit", Pipeline: "web",
		Status: model.ScanCompleted, CreatedAt: now,
	}))
	code, _ = do("DELETE", "/api/v1/scans/sc-audit", adminTok, "")
	require.Equal(t, http.StatusNoContent, code)

	// Channel create (masked config round-trip not needed here).
	code, body = do("POST", "/api/v1/notifications/channels", adminTok,
		`{"name":"ops","kind":"webhook","config":{"url":"http://127.0.0.1:1/hook"},"events":["scan_completed"]}`)
	require.Equal(t, http.StatusCreated, code, string(body))

	// MCP token issue via the admin gate.
	code, body = do("POST", "/api/v1/mcp/token", adminTok, `{"name":"runner"}`)
	require.Equal(t, http.StatusCreated, code, string(body))
	var issuedTok struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(body, &issuedTok))
	require.NotEmpty(t, issuedTok.Token)

	// --- Read surface -----------------------------------------------------
	// Viewer: forbidden (system_admin-only).
	code, body = do("GET", "/api/v1/audit-logs", viewerTok, "")
	require.Equal(t, http.StatusForbidden, code, string(body))
	// Agent (MCP token): REST only accepts console JWTs → 401.
	code, body = do("GET", "/api/v1/audit-logs", issuedTok.Token, "")
	require.Equal(t, http.StatusUnauthorized, code, string(body))

	// Admin: full list (newest first).
	code, body = do("GET", "/api/v1/audit-logs", adminTok, "")
	require.Equal(t, http.StatusOK, code, string(body))
	var entries []*audit.Entry
	require.NoError(t, json.Unmarshal(body, &entries))
	have := map[string]*audit.Entry{}
	for _, e := range entries {
		have[e.Action] = e
	}
	for _, want := range []string{
		audit.ActionLoginFailed, audit.ActionLoginSuccess, audit.ActionRegistered,
		audit.ActionUserCreated, audit.ActionScopeUpdated, audit.ActionScanDeleted,
		audit.ActionChannelCreated, audit.ActionMCPTokenIssued,
	} {
		require.NotNil(t, have[want], "missing audit action %s in %d entries", want, len(entries))
	}
	// Service-level attribution: the scope change must carry the JWT user.
	require.Equal(t, "root", have[audit.ActionScopeUpdated].Actor)
	require.Equal(t, "root", have[audit.ActionUserCreated].Actor)
	// Login failure carries the attempted username and an IP.
	lf := have[audit.ActionLoginFailed]
	require.Equal(t, "root", lf.Actor)
	require.NotEmpty(t, lf.IP)

	// Filter by action.
	code, body = do("GET", "/api/v1/audit-logs?action="+audit.ActionLoginFailed, adminTok, "")
	require.Equal(t, http.StatusOK, code)
	require.NoError(t, json.Unmarshal(body, &entries))
	require.Len(t, entries, 1)

	// Filter by actor + since (future cutoff excludes everything).
	code, body = do("GET", "/api/v1/audit-logs?actor=root&since=2100-01-01", adminTok, "")
	require.Equal(t, http.StatusOK, code)
	require.NoError(t, json.Unmarshal(body, &entries))
	require.Empty(t, entries)

	// with_total envelope.
	code, body = do("GET", "/api/v1/audit-logs?with_total=1&limit=2", adminTok, "")
	require.Equal(t, http.StatusOK, code)
	var env struct {
		Items []*audit.Entry `json:"items"`
		Total int            `json:"total"`
	}
	require.NoError(t, json.Unmarshal(body, &env))
	require.Len(t, env.Items, 2)
	require.Greater(t, env.Total, 2)

	// Bad since → 422.
	code, body = do("GET", "/api/v1/audit-logs?since=not-a-date", adminTok, "")
	require.Equal(t, http.StatusUnprocessableEntity, code, string(body))

	// Selected deletion follows the same system_admin gate; the delete action
	// itself leaves a fresh audit record attributed to the administrator.
	code, body = do("POST", "/api/v1/audit-logs/delete", viewerTok, `{"ids":["`+lf.ID+`"]}`)
	require.Equal(t, http.StatusForbidden, code, string(body))
	code, body = do("POST", "/api/v1/audit-logs/delete", issuedTok.Token, `{"ids":["`+lf.ID+`"]}`)
	require.Equal(t, http.StatusUnauthorized, code, string(body))
	code, body = do("POST", "/api/v1/audit-logs/delete", adminTok, `{"ids":["not-a-uuid"]}`)
	require.Equal(t, http.StatusUnprocessableEntity, code, string(body))

	payload, err := json.Marshal(map[string][]string{"ids": {lf.ID, lf.ID}})
	require.NoError(t, err)
	code, body = do("POST", "/api/v1/audit-logs/delete", adminTok, string(payload))
	require.Equal(t, http.StatusOK, code, string(body))
	var deleted struct {
		Deleted int `json:"deleted"`
	}
	require.NoError(t, json.Unmarshal(body, &deleted))
	require.Equal(t, 1, deleted.Deleted, "duplicate IDs must be deleted once")

	code, body = do("GET", "/api/v1/audit-logs?action="+audit.ActionLoginFailed, adminTok, "")
	require.Equal(t, http.StatusOK, code)
	require.NoError(t, json.Unmarshal(body, &entries))
	require.Empty(t, entries)

	code, body = do("GET", "/api/v1/audit-logs?action="+audit.ActionAuditLogsDeleted, adminTok, "")
	require.Equal(t, http.StatusOK, code)
	require.NoError(t, json.Unmarshal(body, &entries))
	require.Len(t, entries, 1)
	require.Equal(t, "root", entries[0].Actor)
}
