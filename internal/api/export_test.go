package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/intel"
	"github.com/xyuxu/xlens/internal/service/platform"
	projectsvc "github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

const (
	secretRaw    = "AKIAXLENSEXPORTSENTINEL" // per-test random-looking fixture, never a real credential
	sessionRaw   = "SESSION-SENTINEL-XYZ"
	exportProjID = "proj_export"
)

// exportFixture seeds one project with a spread of assets: a secret (raw
// sentinel), a webapp carrying a raw headers attr (never exportable), one
// domain and one URL, all attributed to scan_public via observations.
func exportFixture(t *testing.T, st *storage.Store) {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: exportProjID, Name: "export", CreatedAt: time.Now()}))
	seed := []*asset.Asset{
		{
			ID: "as_secret", ProjectID: exportProjID, Type: asset.TypeSecret, Value: secretRaw,
			Attrs:  map[string]any{"kind": "aws-access-key-id", "from": "https://x.example.com/app.js"},
			Source: "js_secrets", FirstSeen: time.Now().Add(-time.Hour), LastSeen: time.Now(),
		},
		{
			ID: "as_web", ProjectID: exportProjID, Type: asset.TypeWebApp, Value: "https://app.example.com",
			Attrs:  map[string]any{"title": "Backoffice", "headers": map[string]any{"Set-Cookie": sessionRaw}},
			Source: "http_probe", FirstSeen: time.Now().Add(-time.Hour), LastSeen: time.Now(),
		},
		{
			ID: "as_dom", ProjectID: exportProjID, Type: asset.TypeDomain, Value: "example.com",
			Source: "subdomain", FirstSeen: time.Now().Add(-time.Hour), LastSeen: time.Now(),
		},
		{
			ID: "as_url", ProjectID: exportProjID, Type: asset.TypeURL, Value: "https://app.example.com/login",
			Attrs:  map[string]any{"title": "Backoffice", "status_code": 200},
			Source: "crawl", Tags: []string{"auth"}, FirstSeen: time.Now().Add(-time.Hour), LastSeen: time.Now(),
		},
	}
	for _, a := range seed {
		require.NoError(t, st.UpsertAsset(ctx, a))
	}
	// A terminal scan + observation attributing the webapp + url to it, so
	// scan_id filtering (and the public seq addressing form) is covered.
	now := time.Now()
	require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{ID: "ts_export", ProjectID: exportProjID, Name: "e", CreatedAt: now}, nil))
	require.NoError(t, st.CreateScan(ctx, &model.Scan{ID: "scan_export", ProjectID: exportProjID, TargetSetID: "ts_export", Pipeline: "web", Status: model.ScanCompleted, CreatedAt: now}))
	for _, a := range seed[1:3] {
		require.NoError(t, st.RecordObservation(ctx, &model.Observation{
			ID: "obs_" + a.ID, ScanID: "scan_export", StageID: "st", Capability: "http_probe",
			SubjectType: a.Type, SubjectValue: a.Value, State: "new", ObservedAt: now,
		}))
	}
}

type exportEnv struct {
	engine  *gin.Engine
	store   *storage.Store
	session map[string]string // role name -> access token
}

func newExportEnv(t *testing.T) *exportEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	st := storagetest.Open(t)
	exportFixture(t, st)
	log := servicetest.QuietLog()
	services := &service.Services{
		Projects: projectsvc.NewProjectService(st),
		Scans:    servicetest.NewScanSvc(st),
		Queries:  intel.NewQueryService(st, st),
		Audit:    platform.NewAuditService(st, log),
	}
	tokens, err := auth.NewTokenManager([]byte("0123456789abcdef0123456789abcdef"), time.Hour, time.Hour)
	require.NoError(t, err)
	accounts := auth.NewService(st, tokens, log)
	sessions := map[string]string{}
	for name, role := range map[string]user.Role{
		"viewer": user.RoleViewer, "admin": user.RoleAdmin, "sys": user.RoleSystemAdmin,
	} {
		_, err := accounts.CreateUser(t.Context(), name, "password123", role)
		require.NoError(t, err)
		s, err := accounts.Login(t.Context(), name, "password123")
		require.NoError(t, err)
		sessions[name] = s.Token
	}
	engine := gin.New()
	api.New(services, accounts).Mount(engine)
	return &exportEnv{engine: engine, store: st, session: sessions}
}

func (e *exportEnv) get(t *testing.T, as, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+e.session[as])
	rec := httptest.NewRecorder()
	e.engine.ServeHTTP(rec, req)
	return rec
}

// ---------------------------------------------------------------------------
// happy paths per format
// ---------------------------------------------------------------------------

func TestAssetExportCSVDefaultAdmin(t *testing.T) {
	env := newExportEnv(t)
	rec := env.get(t, "admin", "/api/v1/assets/export?project_id="+exportProjID)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Content-Type"), "text/csv")
	require.Contains(t, rec.Header().Get("Content-Disposition"), `attachment; filename=xlens-assets-`)
	body := rec.Body.String()
	require.Equal(t, "\ufeff", body[:3], "UTF-8 BOM")
	lines := strings.Split(strings.TrimSpace(body[3:]), "\n")
	require.Len(t, lines, 5, "header + 4 assets")
	require.Contains(t, lines[0], "id,project_id,type,value")
	require.NotContains(t, body, secretRaw, "secrets are masked by default")
	require.NotContains(t, body, sessionRaw, "raw headers attr never exported")

	// Audit carries the export metadata, without any content.
	entries, err := env.store.ListAudit(t.Context(), audit.Query{Action: "assets_exported", Limit: 10})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Contains(t, entries[0].Detail, "format=csv")
	require.Contains(t, entries[0].Detail, "secrets=masked")
	require.Contains(t, entries[0].Detail, "project="+exportProjID)
	require.Contains(t, entries[0].Detail, "rows=4")
}

func TestAssetExportViewerMaskedAndReadOnlyRoute(t *testing.T) {
	env := newExportEnv(t)
	// The route itself is a GET so read-only viewers may export — with the
	// same masking semantics as every other read endpoint.
	rec := env.get(t, "viewer", "/api/v1/assets/export?project_id="+exportProjID)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), secretRaw)
}

func TestAssetExportJSONStructuredQuery(t *testing.T) {
	env := newExportEnv(t)
	rec := env.get(t, "admin",
		"/api/v1/assets/export?project_id="+exportProjID+"&format=json&type=url,webapp&attr_title=Backoffice&fields=id,type,value&attr_fields=severity,status_code")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Content-Type"), "application/json")
	var items []map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &items))
	require.Len(t, items, 2, "type union + attr filter")
	sawURL, sawWebapp := false, false
	for _, item := range items {
		require.Contains(t, []any{"url", "webapp"}, item["type"])
		attrs := item["attrs"].(map[string]any)
		switch item["type"] {
		case "url":
			sawURL = true
			require.Equal(t, float64(200), attrs["status_code"], "numbers keep their JSON type")
		case "webapp":
			sawWebapp = true
			require.Equal(t, "", attrs["severity"], "missing attrs render as empty, not null-crash")
		}
	}
	require.True(t, sawURL)
	require.True(t, sawWebapp)
	// scan_id via the public seq form (1) resolves to scan_export.
	rec = env.get(t, "admin",
		"/api/v1/assets/export?project_id="+exportProjID+"&format=json&scan_id=1&limit=50")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &items))
	require.Len(t, items, 2, "assets attributed to the scan by observations")
}

func TestAssetExportJSONEmptyProject(t *testing.T) {
	env := newExportEnv(t)
	rec := env.get(t, "admin", "/api/v1/assets/export?project_id=proj_nope&format=json")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "[]", rec.Body.String(), "empty result exports exactly []")
}

func TestAssetExportXLSX(t *testing.T) {
	env := newExportEnv(t)
	rec := env.get(t, "admin", "/api/v1/assets/export?project_id="+exportProjID+"&format=xlsx&fields=id,value,type&limit=3")
	require.Equal(t, http.StatusOK, rec.Code, "xlsx")
	require.Equal(t, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", rec.Header().Get("Content-Type"))
	f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	rows, err := f.GetRows(f.GetSheetName(0))
	require.NoError(t, err)
	require.Len(t, rows, 4, "header + 3 rows (limit applied)")
	require.Equal(t, []string{"id", "value", "type"}, rows[0])
	require.NotContains(t, rec.Body.String(), secretRaw, "secret stays masked inside the workbook")
}

// ---------------------------------------------------------------------------
// plaintext secret privilege
// ---------------------------------------------------------------------------

func TestAssetExportPlaintextSecretsRules(t *testing.T) {
	env := newExportEnv(t)

	// Admin asking for plaintext is rejected outright.
	rec := env.get(t, "admin", "/api/v1/assets/export?project_id="+exportProjID+"&include_secrets=true")
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "system_admin role required")
	require.Empty(t, env.storeMustHaveNoPlaintextAudit(t))

	// Viewer likewise.
	rec = env.get(t, "viewer", "/api/v1/assets/export?project_id="+exportProjID+"&include_secrets=1")
	require.Equal(t, http.StatusForbidden, rec.Code)

	// system_admin without the flag still gets masked output.
	rec = env.get(t, "sys", "/api/v1/assets/export?project_id="+exportProjID)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), secretRaw)

	// system_admin WITH the explicit flag gets plaintext and the high-risk
	// audit record.
	rec = env.get(t, "sys", "/api/v1/assets/export?project_id="+exportProjID+"&include_secrets=true&fields=id,type,value")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), secretRaw, "explicit system_admin reveal is plaintext")

	entries, err := env.store.ListAudit(t.Context(), audit.Query{Action: "assets_exported_plaintext_secrets", Limit: 10})
	require.NoError(t, err)
	require.Len(t, entries, 1, "plaintext export leaves exactly one high-risk record")
	require.Contains(t, entries[0].Detail, "secrets=plaintext")
	require.Contains(t, entries[0].Detail, "rows=4")
	require.Equal(t, "sys", entries[0].Actor, "audit actor is the authenticated principal")

	// The ordinary masked action stayed untouched (exactly one from the sys
	// run above, none from the rejected attempts).
	entries, err = env.store.ListAudit(t.Context(), audit.Query{Action: "assets_exported", Limit: 10})
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func (e *exportEnv) storeMustHaveNoPlaintextAudit(t *testing.T) []*audit.Entry {
	t.Helper()
	entries, err := e.store.ListAudit(t.Context(), audit.Query{Action: "assets_exported_plaintext_secrets", Limit: 10})
	require.NoError(t, err)
	return entries
}

// ---------------------------------------------------------------------------
// validation and filters
// ---------------------------------------------------------------------------

func TestAssetExportValidation(t *testing.T) {
	env := newExportEnv(t)
	cases := []struct {
		path string
		code int
	}{
		{"/api/v1/assets/export?project_id=" + exportProjID + "&format=pdf", http.StatusUnprocessableEntity},
		{"/api/v1/assets/export?project_id=" + exportProjID + "&fields=bogus", http.StatusUnprocessableEntity},
		{"/api/v1/assets/export?project_id=" + exportProjID + "&fields=policy", http.StatusUnprocessableEntity},
		{"/api/v1/assets/export?project_id=" + exportProjID + "&attr_fields=headers", http.StatusUnprocessableEntity},
		{"/api/v1/assets/export?project_id=" + exportProjID + "&attr_fields=context", http.StatusUnprocessableEntity},
		{"/api/v1/assets/export?project_id=" + exportProjID + "&limit=0", http.StatusUnprocessableEntity},
		{"/api/v1/assets/export?project_id=" + exportProjID + "&limit=-5", http.StatusUnprocessableEntity},
		{"/api/v1/assets/export?project_id=" + exportProjID + "&limit=999999", http.StatusUnprocessableEntity},
		{"/api/v1/assets/export?project_id=" + exportProjID + "&type=server", http.StatusBadRequest},
		{"/api/v1/assets/export?project_id=" + exportProjID + "&status_code=abc", http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			rec := env.get(t, "admin", tc.path)
			require.Equal(t, tc.code, rec.Code, "body: %s", rec.Body.String())
			require.NotContains(t, rec.Body.String(), secretRaw)
		})
	}
}

func TestAssetExportFilters(t *testing.T) {
	env := newExportEnv(t)
	fetch := func(t *testing.T, suffix string) []map[string]any {
		rec := env.get(t, "admin", "/api/v1/assets/export?project_id="+exportProjID+"&format=json"+suffix)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var items []map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &items))
		return items
	}
	require.Len(t, fetch(t, "&type=domain"), 1)
	require.Len(t, fetch(t, "&type=secret"), 1)
	require.Len(t, fetch(t, "&tag=auth"), 1)
	require.Len(t, fetch(t, "&status_code=200"), 1)
	require.Len(t, fetch(t, "&search=example.com"), 4)
	require.Len(t, fetch(t, "&limit=2"), 2)
	// include_suppressed=1 is accepted (nothing suppressed here).
	require.Len(t, fetch(t, "&include_suppressed=1"), 4)
}

func TestAssetExportRawMaterialNeverExported(t *testing.T) {
	env := newExportEnv(t)
	for _, format := range []string{"csv", "json"} {
		t.Run(format, func(t *testing.T) {
			rec := env.get(t, "admin", "/api/v1/assets/export?project_id="+exportProjID+"&format="+format+"&attr_fields=title,kind")
			require.Equal(t, http.StatusOK, rec.Code)
			require.NotContains(t, rec.Body.String(), sessionRaw, "raw header attr")
			require.NotContains(t, rec.Body.String(), "headers", "the unselectable key is not selectable at all")
		})
	}
}
