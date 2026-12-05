package api_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/finding"
	intel "github.com/xyuxu/xlens/internal/service/intel"
	"github.com/xyuxu/xlens/internal/service/pagewatch"
	projectsvc "github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/service/sensitive"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

const (
	ruleP1 = "proj_rules"
	ruleP2 = "proj_other"
)

type spwEnv struct {
	engine   *gin.Engine
	store    *storage.Store
	db       *sql.DB
	session  map[string]string // viewer|admin|sys → access token
	rules    *sensitive.RuleService
	watches  *pagewatch.Service
	findings *finding.Service
}

// newSPWEnv wires the full stack over one real PostgreSQL test store:
// projects, sensitive rules, page watches and the shared finding domain
// (service + transport), plus the three-role auth fixture.
func newSPWEnv(t *testing.T) *spwEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store, db := storagetest.OpenWithDB(t)
	ctx := t.Context()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: ruleP1, Name: "rules", CreatedAt: now}))
	require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: ruleP2, Name: "other", CreatedAt: now}))

	nowFn := func() time.Time { return time.Now().UTC() }
	rules := sensitive.NewRuleService(storage.NewSensitiveRuleRepo(db), sensitive.WithClock(nowFn))
	watches := pagewatch.New(storage.NewPageWatchRepo(db), pagewatch.WithClock(nowFn))
	findings := finding.New(storage.NewFindingRepo(db))

	log := servicetest.QuietLog()
	services := &service.Services{
		Projects:       projectsvc.NewProjectService(store),
		Queries:        intel.NewQueryService(store, store),
		SensitiveRules: rules,
		PageWatch:      watches,
		Findings:       findings,
	}
	tokens, err := auth.NewTokenManager([]byte("0123456789abcdef0123456789abcdef"), time.Hour, time.Hour)
	require.NoError(t, err)
	accounts := auth.NewService(store, tokens, log)
	sessions := map[string]string{}
	for name, role := range map[string]user.Role{
		"viewer": user.RoleViewer, "admin": user.RoleAdmin, "sys": user.RoleSystemAdmin,
	} {
		_, err := accounts.CreateUser(ctx, name, "password123", role)
		require.NoError(t, err)
		s, err := accounts.Login(ctx, name, "password123")
		require.NoError(t, err)
		sessions[name] = s.Token
	}
	engine := gin.New()
	api.New(services, accounts).Mount(engine)
	return &spwEnv{engine: engine, store: store, db: db, session: sessions, rules: rules, watches: watches, findings: findings}
}

func (e *spwEnv) do(t *testing.T, method, as, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == "" {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader([]byte(body))
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if as != "" {
		req.Header.Set("Authorization", "Bearer "+e.session[as])
	}
	rec := httptest.NewRecorder()
	e.engine.ServeHTTP(rec, req)
	return rec
}

func (e *spwEnv) createRule(t *testing.T, as, projectID, id, name, pattern string) int {
	t.Helper()
	body := fmt.Sprintf(`{"project_id":%q, "id":%q, "name":%q, "pattern":%q, "severity":"high"}`, projectID, id, name, pattern)
	rec := e.do(t, http.MethodPost, as, "/api/v1/sensitive/rules", body)
	return rec.Code
}

// ---------------------------------------------------------------------------
// nil-service gates
// ---------------------------------------------------------------------------

func TestSensitiveAndPageWatchNilServiceIs501(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := storagetest.Open(t)
	engine := gin.New()
	api.New(&service.Services{Projects: projectsvc.NewProjectService(st)}, nil).Mount(engine)
	for _, path := range []string{
		"/api/v1/sensitive/rules",
		"/api/v1/sensitive/rules/some-id",
		"/api/v1/page-watches?project_id=p",
		"/api/v1/page-watches/pw_1?project_id=p",
		"/api/v1/page-watches/pw_1/observations?project_id=p",
		"/api/v1/page-watches/pw_1/observations/latest/content?project_id=p",
		"/api/v1/page-watches/pw_1/observations/1/content?project_id=p",
		"/api/v1/page-watches/pw_1/diff?project_id=p",
		"/api/v1/assets/triage?project_id=p",
		"/api/v1/assets/triage/a-1?project_id=p",
		"/api/v1/assets/a-1/content?project_id=p",
	} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotImplemented, rec.Code, path)
	}
	// Writes also 501 (and the viewer 403 from the middleware wins before the
	// gate only for POST-as-viewer when auth is configured; with nil auth the
	// gate itself answers).
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/sensitive/rules"},
		{http.MethodPut, "/api/v1/sensitive/rules/x"},
		{http.MethodDelete, "/api/v1/sensitive/rules/x"},
		{http.MethodPost, "/api/v1/page-watches"},
		{http.MethodPut, "/api/v1/page-watches/pw_1?project_id=p"},
		{http.MethodPut, "/api/v1/assets/triage/a-1"},
	} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		require.Equal(t, http.StatusNotImplemented, rec.Code, tc.method+" "+tc.path)
	}
}

// ---------------------------------------------------------------------------
// sensitive rules: CRUD, roles, scope isolation
// ---------------------------------------------------------------------------

func TestSensitiveRulesListAndDetail(t *testing.T) {
	env := newSPWEnv(t)
	require.Equal(t, http.StatusCreated, env.createRule(t, "sys", "", "global-legacy", "Legacy Key", `LEGACY-[0-9]{4}`))
	require.Equal(t, http.StatusCreated, env.createRule(t, "admin", ruleP1, "p1-alpha", "Alpha", `ALPHA-[0-9]{4}`))

	// Project view shows builtins + global customs + project customs.
	rec := env.do(t, http.MethodGet, "viewer", "/api/v1/sensitive/rules?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var list []map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	var sawBuiltin, sawGlobal, sawProject bool
	for _, rule := range list {
		switch rule["id"] {
		case "aws-access-key-id":
			sawBuiltin = true
		case "global-legacy":
			sawGlobal = true
		case "p1-alpha":
			sawProject = true
		}
	}
	require.True(t, sawBuiltin && sawGlobal && sawProject)

	// Global view (empty project_id) shows only global customs.
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/sensitive/rules", "")
	require.Equal(t, http.StatusOK, rec.Code)
	list = nil
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list, 1)
	require.Equal(t, "global-legacy", list[0]["id"])
	// Another project is isolated from p1's custom rule.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/sensitive/rules?project_id="+ruleP2+"&source=custom&search=alpha", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "[]", strings.TrimRight(rec.Body.String(), "\n"))

	// Detail by ref and public builtin ref; dual addressing by project seq.
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/sensitive/rules/p1-alpha?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "p1-alpha")
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/sensitive/rules/builtin:aws-access-key-id?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"source":"builtin"`)
	// Project seq "1" resolves like the full id.
	seqRec := env.do(t, http.MethodGet, "viewer", "/api/v1/sensitive/rules?project_id=1&source=custom", "")
	require.Equal(t, http.StatusOK, seqRec.Code)

	// Public address form works for the project seq too: the first project
	// created carries seq 1.
	p, err := env.store.GetProjectBySeq(t.Context(), 1)
	require.NoError(t, err)
	require.Equal(t, ruleP1, p.ID)
}

func TestSensitiveRulesGlobalPrivilegeAndIsolation(t *testing.T) {
	env := newSPWEnv(t)
	require.Equal(t, http.StatusCreated, env.createRule(t, "sys", "", "global-corp", "Corp Key", `CORP-[0-9]{4}`))
	require.Equal(t, http.StatusCreated, env.createRule(t, "admin", ruleP1, "p1-token", "P1 Token", `P1-[0-9]{4}`))

	// project admin cannot create a global rule (empty project_id).
	require.Equal(t, http.StatusForbidden, env.createRule(t, "admin", "", "global-sneak", "Sneak", `SNEAK-[0-9]{4}`))
	require.Equal(t, http.StatusCreated, env.createRule(t, "sys", "", "global-sneak2", "Sneak2", `SNEAK2-[0-9]{4}`))

	// project admin cannot update/delete the global rule from project scope.
	rec := env.do(t, http.MethodPut, "admin", "/api/v1/sensitive/rules/global-corp?project_id="+ruleP1,
		`{"name":"hijacked","pattern":"x"}`)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "read-only from project scope")
	rec = env.do(t, http.MethodDelete, "admin", "/api/v1/sensitive/rules/global-corp?project_id="+ruleP1, "")
	require.Equal(t, http.StatusForbidden, rec.Code)

	// another project's rule is 404, not 403: isolation stays invisible.
	rec = env.do(t, http.MethodPut, "admin", "/api/v1/sensitive/rules/p1-token?project_id="+ruleP2, `{"name":"x","pattern":"P1-[0-9]{4}"}`)
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	rec = env.do(t, http.MethodDelete, "admin", "/api/v1/sensitive/rules/p1-token?project_id="+ruleP2, "")
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())

	// empty project_id updates target the global catalog: system_admin only.
	rec = env.do(t, http.MethodPut, "admin", "/api/v1/sensitive/rules/global-corp", `{"name":"v2","pattern":"CORP2-[0-9]{4}"}`)
	require.Equal(t, http.StatusForbidden, rec.Code)
	rec = env.do(t, http.MethodPut, "sys", "/api/v1/sensitive/rules/global-corp", `{"name":"v2","pattern":"CORP2-[0-9]{4}"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "v2")

	// the global path refuses project-owned rows.
	rec = env.do(t, http.MethodPut, "sys", "/api/v1/sensitive/rules/p1-token", `{"name":"v3","pattern":"P1-[0-9]{4}"}`)
	require.Equal(t, http.StatusNotFound, rec.Code)
	rec = env.do(t, http.MethodDelete, "sys", "/api/v1/sensitive/rules/p1-token", "")
	require.Equal(t, http.StatusNotFound, rec.Code)

	// global delete by system_admin works.
	rec = env.do(t, http.MethodDelete, "sys", "/api/v1/sensitive/rules/global-corp", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "deleted")

	// id must be addressable, not mutable.
	require.Equal(t, http.StatusCreated, env.createRule(t, "admin", ruleP1, "p1-fixed", "Fixed", `FIX-[0-9]{4}`))
	rec = env.do(t, http.MethodPut, "admin", "/api/v1/sensitive/rules/p1-fixed?project_id="+ruleP1, `{"id":"other-id","name":"x","pattern":"FIX-[0-9]{4}"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestSensitiveRulesValidationAndFilters(t *testing.T) {
	env := newSPWEnv(t)
	// rule validation lives in the service; the transport maps it to 422.
	for _, spec := range []string{
		`{"project_id":"` + ruleP1 + `", "id":"bad","name":"bad","pattern":"(","severity":"high"}`,
		`{"project_id":"` + ruleP1 + `", "id":"empty-match","name":"bad","pattern":".*","severity":"high"}`,
		`{"project_id":"` + ruleP1 + `", "id":"bad-sev","name":"bad","pattern":"X-[0-9]","severity":"apocalyptic"}`,
	} {
		rec := env.do(t, http.MethodPost, "admin", "/api/v1/sensitive/rules", spec)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, spec)
	}
	// duplicate id → 409.
	require.Equal(t, http.StatusCreated, env.createRule(t, "admin", ruleP1, "dup-once", "D1", `D1-[0-9]{4}`))
	rec := env.do(t, http.MethodPost, "admin", "/api/v1/sensitive/rules",
		`{"project_id":"`+ruleP1+`","id":"dup-once","name":"D2","pattern":"D2-[0-9]{4}"}`)
	require.Equal(t, http.StatusConflict, rec.Code)
	// viewer cannot write.
	require.Equal(t, http.StatusForbidden, env.createRule(t, "viewer", ruleP1, "v-rule", "V", `V-[0-9]{4}`))
	// bad query values → 400.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/sensitive/rules?project_id="+ruleP1+"&source=nope", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/sensitive/rules?project_id="+ruleP1+"&enabled=maybe", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)

	// search/source/enabled filters + with_total envelope.
	require.Equal(t, http.StatusCreated, env.createRule(t, "admin", ruleP1, "alpha-token", "Alpha Token", `ALPHA-[0-9]{4}`))
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/sensitive/rules?project_id="+ruleP1+"&search=alpha%20token", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "alpha-token")
	var page map[string]any
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/sensitive/rules?project_id="+ruleP1+"&source=custom&with_total=1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Contains(t, page, "items")
	require.Contains(t, page, "total")
	require.Greater(t, page["total"].(float64), float64(1))
}

func TestSensitiveRulesEnableDisableScopes(t *testing.T) {
	env := newSPWEnv(t)
	require.Equal(t, http.StatusCreated, env.createRule(t, "sys", "", "global-gamma", "Gamma", `GAMMA-[0-9]{4}`))

	// Project override on a builtin as admin: explicit enable entry point.
	rec := env.do(t, http.MethodPost, "admin", "/api/v1/sensitive/rules/builtin:aws-access-key-id/enable",
		`{"project_id":"`+ruleP1+`","enabled":false}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/sensitive/rules/aws-access-key-id?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"enabled":false`)
	// Other project unaffected.
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/sensitive/rules/aws-access-key-id?project_id="+ruleP2, "")
	require.Contains(t, rec.Body.String(), `"enabled":true`)

	// the /disable spelling is the explicit off-switch.
	rec = env.do(t, http.MethodPost, "admin", "/api/v1/sensitive/rules/global-gamma/disable", `{"project_id":"`+ruleP1+`"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/sensitive/rules/global-gamma?project_id="+ruleP1, "")
	require.Contains(t, rec.Body.String(), `"enabled":false`)
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/sensitive/rules/global-gamma?project_id="+ruleP2, "")
	require.Contains(t, rec.Body.String(), `"enabled":true`)

	// Global toggle (empty project_id): admin 403, builtin refused, sys OK.
	rec = env.do(t, http.MethodPost, "admin", "/api/v1/sensitive/rules/global-gamma/enable?enabled=true", "")
	require.Equal(t, http.StatusForbidden, rec.Code)
	rec = env.do(t, http.MethodPost, "sys", "/api/v1/sensitive/rules/builtin:aws-access-key-id/enable?enabled=true", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "no global toggle")
	rec = env.do(t, http.MethodPost, "sys", "/api/v1/sensitive/rules/global-gamma/enable?enabled=true", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"enabled":true`)

	// engine snapshot reflects the project view.
	engine, err := env.rules.EngineForProject(t.Context(), ruleP1)
	require.NoError(t, err)
	require.NotNil(t, engine)
	found := map[string]bool{}
	for _, rule := range engine.Rules() {
		found[rule.ID] = true
	}
	require.False(t, found["aws-access-key-id"], "disabled via override")
	require.False(t, found["global-gamma"], "disabled via override")
}

// ---------------------------------------------------------------------------
// page watches: CRUD, history, content/diff access tiers
// ---------------------------------------------------------------------------

// seedHistory simulates the executor: two fetched bodies through the service
// (no HTTP), yielding two observations with distinct hashes.
func seedHistory(t *testing.T, env *spwEnv, projectID string, urlSeq int) (watch map[string]any, obsIDs []int64) {
	t.Helper()
	ctx := t.Context()
	w, err := env.watches.CreateWatch(ctx, pagewatch.CreateWatchRequest{
		ProjectID: projectID, URL: fmt.Sprintf("https://example.com/status-%d", urlSeq), Interval: time.Minute,
	})
	require.NoError(t, err)
	rec, err := env.watches.RecordFetch(ctx, projectID, w.ID, pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("<html>ok v1</html>"), ContentType: "text/html",
	})
	require.NoError(t, err)
	require.Equal(t, pagewatch.ChangeBoth, rec.ChangeKind)
	rec2, err := env.watches.RecordFetch(ctx, projectID, w.ID, pagewatch.FetchResult{
		StatusCode: 200, Body: []byte("<html>ok v2</html>"), ContentType: "text/html",
	})
	require.NoError(t, err)
	require.Equal(t, pagewatch.ChangeBody, rec2.ChangeKind)
	return map[string]any{"id": w.ID, "url": w.URL}, []int64{rec.Observation.ID, rec2.Observation.ID}
}

func TestPageWatchCRUDAndScheduleValidation(t *testing.T) {
	env := newSPWEnv(t)
	ctx := t.Context()

	// create: happy path (interval_seconds transport spelling).
	rec := env.do(t, http.MethodPost, "admin", "/api/v1/page-watches",
		`{"project_id":"`+ruleP1+`","url":"https://example.com/app.js","kind":"js","interval_seconds":900,"enabled":true}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	watchID, _ := created["id"].(string)
	require.NotEmpty(t, watchID)

	// viewer cannot write.
	rec = env.do(t, http.MethodPost, "viewer", "/api/v1/page-watches",
		`{"project_id":"`+ruleP1+`","url":"https://example.com/v","interval_seconds":900}`)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// schedule validation (service) → 422 via ErrInvalidWatch.
	for _, bad := range []string{
		`{"project_id":"` + ruleP1 + `","url":"https://example.com/x","interval_seconds":30}`,                     // below floor
		`{"project_id":"` + ruleP1 + `","url":"https://example.com/x","interval_seconds":900,"cron":"0 4 * * *"}`, // both
		`{"project_id":"` + ruleP1 + `","url":"ftp://example.com","interval_seconds":900}`,                        // scheme
		`{"project_id":"` + ruleP1 + `","url":"https://example.com/x","kind":"bogus","interval_seconds":900}`,
	} {
		rec = env.do(t, http.MethodPost, "admin", "/api/v1/page-watches", bad)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, bad)
	}
	// missing project_id → 422.
	rec = env.do(t, http.MethodPost, "admin", "/api/v1/page-watches", `{"url":"https://example.com/x","interval_seconds":900}`)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	// duplicate URL in the same project → 409.
	rec = env.do(t, http.MethodPost, "admin", "/api/v1/page-watches",
		`{"project_id":"`+ruleP1+`","url":"https://example.com/app.js","interval_seconds":1800}`)
	require.Equal(t, http.StatusConflict, rec.Code)

	// list + with_total + project isolation.
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/page-watches?project_id="+ruleP1+"&with_total=1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var page map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Equal(t, float64(1), page["total"])
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches?project_id="+ruleP2, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "[]", strings.TrimRight(rec.Body.String(), "\n"))

	// detail + partial update + enable/disable endpoints.
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/page-watches/"+watchID+"?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "example.com/app.js")
	rec = env.do(t, http.MethodPost, "admin", "/api/v1/page-watches/"+watchID+"/disable?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"enabled":false`)
	rec = env.do(t, http.MethodPost, "admin", "/api/v1/page-watches/"+watchID+"/enable?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"enabled":true`)
	rec = env.do(t, http.MethodPut, "admin", "/api/v1/page-watches/"+watchID+"?project_id="+ruleP1,
		`{"interval_seconds":3600}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "3600")

	// cross-project access is 404.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches/"+watchID+"?project_id="+ruleP2, "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	rec = env.do(t, http.MethodDelete, "admin", "/api/v1/page-watches/"+watchID+"?project_id="+ruleP2, "")
	require.Equal(t, http.StatusNotFound, rec.Code)

	// delete and read-after-delete.
	rec = env.do(t, http.MethodDelete, "admin", "/api/v1/page-watches/"+watchID+"?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches/"+watchID+"?project_id="+ruleP1, "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	_ = ctx
}

func TestPageWatchObservationsAndBodyAccessTiers(t *testing.T) {
	env := newSPWEnv(t)
	watch, obsIDs := seedHistory(t, env, ruleP1, 1)
	watchID := watch["id"].(string)

	// Observation metadata is visible to viewers (status/hash/similarity)…
	rec := env.do(t, http.MethodGet, "viewer", "/api/v1/page-watches/"+watchID+"/observations?project_id="+ruleP1+"&with_total=1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var page map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Equal(t, float64(2), page["total"])
	require.NotContains(t, rec.Body.String(), "ok v1", "observation rows never embed the body")

	// …while the raw bodies are admin-only.
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/page-watches/"+watchID+"/observations/latest/content?project_id="+ruleP1, "")
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "viewer role cannot access")
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/page-watches/"+watchID+"/observations/"+fmt.Sprint(obsIDs[1])+"/content?project_id="+ruleP1, "")
	require.Equal(t, http.StatusForbidden, rec.Code)
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/page-watches/"+watchID+"/diff?project_id="+ruleP1, "")
	require.Equal(t, http.StatusForbidden, rec.Code)

	// admin: latest content + observation content + diff.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches/"+watchID+"/observations/latest/content?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "ok v2")
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches/"+watchID+"/observations/"+fmt.Sprint(obsIDs[1])+"/content?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "ok v2")
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches/"+watchID+"/diff?project_id="+ruleP1+"&from="+
		fmt.Sprint(obsIDs[0])+"&to="+fmt.Sprint(obsIDs[1]), "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "v1")
	require.Contains(t, rec.Body.String(), "v2")
	// default diff picks the two latest observations.
	rec = env.do(t, http.MethodGet, "sys", "/api/v1/page-watches/"+watchID+"/diff?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)

	// unseeded watch: diff without two observations is a 400 hint, not a 500.
	bare, err := env.watches.CreateWatch(t.Context(), pagewatch.CreateWatchRequest{
		ProjectID: ruleP1, URL: "https://example.com/bare", Interval: time.Hour,
	})
	require.NoError(t, err)
	require.NoError(t, err)
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches/"+bare.ID+"/diff?project_id="+ruleP1, "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches/"+bare.ID+"/observations/latest/content?project_id="+ruleP1, "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	// bad obs id forms → 400.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches/"+watchID+"/observations/zero/content?project_id="+ruleP1, "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	// observation of another watch → 404 by watch affinity.
	other, obs := seedHistory(t, env, ruleP1, 2)
	_ = other
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/page-watches/"+bare.ID+"/observations/"+fmt.Sprint(obs[1])+"/content?project_id="+ruleP1, "")
	require.Equal(t, http.StatusNotFound, rec.Code)
}

// ---------------------------------------------------------------------------
// finding triage
// ---------------------------------------------------------------------------

func TestAssetTriageLifecycle(t *testing.T) {
	env := newSPWEnv(t)
	ctx := t.Context()
	// Triage rows reference real assets (FK); seed the subjects first.
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"a-1", "a-2", "a-3"} {
		require.NoError(t, env.store.UpsertAsset(ctx, &asset.Asset{
			ID: id, ProjectID: ruleP1, Type: asset.TypeVulnerability,
			Value: "CVE-2026-" + id, FirstSeen: now, LastSeen: now,
		}))
	}

	// viewer reads the (empty) set.
	rec := env.do(t, http.MethodGet, "viewer", "/api/v1/assets/triage?project_id="+ruleP1+"&with_total=1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"total":0`)

	// admin sets a verdict; bad status is 422.
	rec = env.do(t, http.MethodPut, "admin", "/api/v1/assets/triage/a-1",
		`{"project_id":"`+ruleP1+`","status":"confirmed","note":"verified exploit"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"status":"confirmed"`)
	require.Contains(t, rec.Body.String(), `"updated_by":"admin"`, "actor attribution from the principal")
	rec = env.do(t, http.MethodPut, "admin", "/api/v1/assets/triage/a-2",
		`{"project_id":"`+ruleP1+`","status":"wat"}`)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	// viewer cannot write (read-only middleware), admin can read and filter.
	rec = env.do(t, http.MethodPut, "viewer", "/api/v1/assets/triage/a-1",
		`{"project_id":"`+ruleP1+`","status":"ignored"}`)
	require.Equal(t, http.StatusForbidden, rec.Code)
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/triage?project_id="+ruleP1+"&status=confirmed", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "a-1")
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/triage?project_id="+ruleP1+"&status=bogus", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)

	// detail read
	rec = env.do(t, http.MethodGet, "viewer", "/api/v1/assets/triage/a-1?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code)

	// unknown triage row is 404; cross-project stays 404.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/triage/nope?project_id="+ruleP1, "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/triage/a-1?project_id="+ruleP2, "")
	require.Equal(t, http.StatusNotFound, rec.Code)

	// every status of the whitelist round-trips.
	for _, status := range []string{"new", "confirmed", "ignored", "false_positive", "resolved"} {
		rec = env.do(t, http.MethodPut, "admin", "/api/v1/assets/triage/a-3",
			`{"project_id":"`+ruleP1+`","status":"`+status+`"}`)
		require.Equal(t, http.StatusOK, rec.Code, status)
	}
}

func TestAssetTriageCrossProjectWrite(t *testing.T) {
	env := newSPWEnv(t)
	ctx := t.Context()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, env.store.UpsertAsset(ctx, &asset.Asset{
		ID: "a-1", ProjectID: ruleP1, Type: asset.TypeVulnerability,
		Value: "CVE-2026-1", FirstSeen: now, LastSeen: now,
	}))
	rec := env.do(t, http.MethodPut, "admin", "/api/v1/assets/triage/a-1",
		`{"project_id":"`+ruleP2+`","status":"confirmed"}`)
	require.Equal(t, http.StatusNotFound, rec.Code, "A's asset must not inherit B's triage")
	_, err := env.findings.GetTriage(ctx, ruleP2, "a-1")
	require.ErrorIs(t, err, storage.ErrFindingTriageNotFound)
	_, err = env.findings.GetTriage(ctx, ruleP1, "a-1")
	require.ErrorIs(t, err, storage.ErrFindingTriageNotFound)
}
