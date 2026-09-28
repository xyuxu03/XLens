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
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage"
)

// TestViewerSecretMaskingSQLite guards the viewer-role secret masking on the
// REST asset surfaces: secret asset values and raw match contexts are masked
// for viewer JWTs while the static token (agent) and admin JWTs keep
// cleartext. 批次 4.
func TestViewerSecretMaskingSQLite(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "masking.db")
	ctx := t.Context()
	require.NoError(t, storage.Migrate(ctx, dbPath))
	db, err := storage.Connect(ctx, dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := storage.NewStore(db)

	tm, err := auth.NewTokenManager([]byte("masking-secret-0123456789abcdef00"), time.Hour, 24*time.Hour)
	require.NoError(t, err)
	authSvc := auth.NewService(store, tm, nil)
	svc := service.New(store, store, store, planner.New(mapcidr.New()), nil, nil, nil, "", nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(gin.Recovery())
	api.New(svc, authSvc, "master-token").Mount(router)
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

	// First account bootstraps system_admin; a viewer account is created by it.
	admin, err := authSvc.Register(ctx, "admin", "Admin12345")
	require.NoError(t, err)
	_, err = authSvc.CreateUser(ctx, "viewer", "Viewer12345", user.RoleViewer)
	require.NoError(t, err)
	viewer, err := authSvc.Login(ctx, "viewer", "Viewer12345")
	require.NoError(t, err)

	// Project + a mined secret asset.
	code, body := do("POST", "/api/v1/projects", admin.Token, `{"name":"masking"}`)
	require.Equal(t, http.StatusCreated, code, string(body))
	var proj asset.Project
	require.NoError(t, json.Unmarshal(body, &proj))
	const secret = "AKID1234567890wxyzab"
	now := time.Now()
	require.NoError(t, store.UpsertAsset(ctx, &asset.Asset{
		ID: "a-sec", ProjectID: proj.ID, Type: asset.TypeSecret, Value: secret,
		Attrs:     map[string]any{"kind": "aws_access_key", "context": "key=" + secret + ";"},
		Source:    "js",
		FirstSeen: now, LastSeen: now,
	}))

	list := func(token string) []asset.Asset {
		code, body := do("GET", "/api/v1/assets?project_id="+proj.ID, token, "")
		require.Equal(t, http.StatusOK, code, string(body))
		var out []asset.Asset
		require.NoError(t, json.Unmarshal(body, &out))
		require.Len(t, out, 1)
		return out
	}

	// Agent token / admin JWT: cleartext + raw context.
	for _, tok := range []string{"master-token", admin.Token} {
		got := list(tok)[0]
		require.Equal(t, secret, got.Value, "agent/admin see cleartext")
		require.Contains(t, got.Attrs, "context")
	}

	// Viewer JWT: masked value, context scrubbed, kind survives.
	got := list(viewer.Token)[0]
	require.Equal(t, "AKID…‹masked›…ab", got.Value)
	require.NotContains(t, got.Attrs, "context")
	require.Equal(t, "aws_access_key", got.Attrs["kind"])

	// Single asset + graph surface follow the same rule.
	secID := got.ID
	code, body = do("GET", "/api/v1/assets/"+secID, viewer.Token, "")
	require.Equal(t, http.StatusOK, code)
	var one asset.Asset
	require.NoError(t, json.Unmarshal(body, &one))
	require.Equal(t, "AKID…‹masked›…ab", one.Value)

	code, body = do("GET", "/api/v1/assets/"+secID+"/graph", viewer.Token, "")
	require.Equal(t, http.StatusOK, code)
	var g struct {
		Asset *asset.Asset `json:"asset"`
	}
	require.NoError(t, json.Unmarshal(body, &g))
	require.Equal(t, "AKID…‹masked›…ab", g.Asset.Value)

	// The viewer is still read-only.
	code, _ = do("POST", "/api/v1/projects", viewer.Token, `{"name":"nope"}`)
	require.Equal(t, http.StatusForbidden, code)
}
