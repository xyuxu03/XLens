package api_test

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// workersResizer is the same fake the service tests use — an in-memory slot
// map with no goroutines, so the API role tests touch no real pool.
type workersResizer struct{ slots map[string]int }

// newWorkersResizer seeds a fake resizer with every REGISTERED capability at
// the default target (1) — Current() reads the whole registry, so the fake
// must cover it, exactly like the production pool does.
func newWorkersResizer() *workersResizer {
	slots := map[string]int{}
	for _, name := range pipeline.CapabilityNames() {
		slots[name] = 1
	}
	return &workersResizer{slots: slots}
}

func (f *workersResizer) ResizeSlots(capability string, n int) error {
	f.slots[capability] = n
	return nil
}

func (f *workersResizer) TargetSlots(capability string) (int, error) {
	if _, ok := f.slots[capability]; !ok {
		return 0, errors.New("unknown capability")
	}
	return f.slots[capability], nil
}

// Capabilities reports the seeded registry set (the fake pool's served set).
func (f *workersResizer) Capabilities() []string {
	out := make([]string, 0, len(f.slots))
	for name := range f.slots {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// workersApp is one mounted Router plus the three role tokens.
type workersApp struct {
	engine   *gin.Engine
	sessions map[string]string // viewer|admin|sys → access token
}

// newWorkersApp mounts the /settings/workers surface. wiring nil = the
// Router's optional service stays unset (501 behavior under system_admin).
func newWorkersApp(t *testing.T, wiring platform.SlotResizer) *workersApp {
	t.Helper()
	gin.SetMode(gin.TestMode)
	st := storagetest.Open(t)
	log := servicetest.QuietLog()
	services := &service.Services{}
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
	router := api.New(services, accounts)
	if wiring != nil {
		router = router.WithWorkerSettings(platform.NewWorkerSettingsService(wiring, nil))
	}
	router.Mount(engine)
	return &workersApp{engine: engine, sessions: sessions}
}

func (a *workersApp) do(method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	a.engine.ServeHTTP(rec, req)
	return rec
}

func TestWorkerSettingsRoleMatrix(t *testing.T) {
	resizer := newWorkersResizer()
	app := newWorkersApp(t, resizer)

	t.Run("system_admin GET and PUT work", func(t *testing.T) {
		rec := app.do(http.MethodGet, "/api/v1/settings/workers", "", app.sessions["sys"])
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"capabilities"`)
		// the response carries the slot map + nothing else secret-ish.
		require.NotContains(t, rec.Body.String(), "password")
		require.NotContains(t, rec.Body.String(), "proxy")

		rec = app.do(http.MethodPut, "/api/v1/settings/workers",
			`{"capabilities":{"resolve":8}}`, app.sessions["sys"])
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"resolve":8`)
		require.Equal(t, 8, resizer.slots["resolve"], "the live pool was hot-resized")
	})

	t.Run("profile selector applies a built-in tier", func(t *testing.T) {
		rec := app.do(http.MethodGet, "/api/v1/settings/workers", "", app.sessions["sys"])
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"profiles"`)
		require.Contains(t, rec.Body.String(), `"轻量"`)
		require.Contains(t, rec.Body.String(), `"标准"`)
		require.Contains(t, rec.Body.String(), `"高性能"`)

		rec = app.do(http.MethodPut, "/api/v1/settings/workers",
			`{"profile":"light"}`, app.sessions["sys"])
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"profile":"light"`)
		require.Equal(t, 64, resizer.slots["resolve"])
		require.Equal(t, 32, resizer.slots["http_probe"])

		// both profile and capabilities is rejected without resizing
		rec = app.do(http.MethodPut, "/api/v1/settings/workers",
			`{"profile":"performance","capabilities":{"resolve":3}}`, app.sessions["sys"])
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
		require.Equal(t, 64, resizer.slots["resolve"])

		rec = app.do(http.MethodPut, "/api/v1/settings/workers",
			`{"profile":"nope"}`, app.sessions["sys"])
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

		// Keep the existing assertion below meaningful.
		rec = app.do(http.MethodPut, "/api/v1/settings/workers",
			`{"capabilities":{"resolve":8}}`, app.sessions["sys"])
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, 8, resizer.slots["resolve"])
	})

	t.Run("viewer and admin get 403 from the admin group", func(t *testing.T) {
		for _, who := range []string{"viewer", "admin"} {
			rec := app.do(http.MethodGet, "/api/v1/settings/workers", "", app.sessions[who])
			require.Equal(t, http.StatusForbidden, rec.Code, who)
			rec = app.do(http.MethodPut, "/api/v1/settings/workers",
				`{"capabilities":{"resolve":1}}`, app.sessions[who])
			require.Equal(t, http.StatusForbidden, rec.Code, who)
		}
		// and nothing resized behind the 403s
		require.Equal(t, 8, resizer.slots["resolve"])
	})

	t.Run("anonymous is 401", func(t *testing.T) {
		rec := app.do(http.MethodGet, "/api/v1/settings/workers", "", "")
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}

func TestWorkerSettingsNilServiceIs501(t *testing.T) {
	app := newWorkersApp(t, nil)
	rec := app.do(http.MethodGet, "/api/v1/settings/workers", "", app.sessions["sys"])
	require.Equal(t, http.StatusNotImplemented, rec.Code, rec.Body.String())
	rec = app.do(http.MethodPut, "/api/v1/settings/workers",
		`{"capabilities":{"resolve":2}}`, app.sessions["sys"])
	require.Equal(t, http.StatusNotImplemented, rec.Code, rec.Body.String())
}

func TestWorkerSettingsValidationSurfaces(t *testing.T) {
	resizer := newWorkersResizer()
	app := newWorkersApp(t, resizer)

	for name, body := range map[string]string{
		"unknown capability": `{"capabilities":{"not-a-cap":3}}`,
		"negative":           `{"capabilities":{"resolve":-2}}`,
		"above max":          `{"capabilities":{"resolve":99999}}`,
		"missing map":        `{}`,
		"malformed json":     `{`,
	} {
		t.Run(name, func(t *testing.T) {
			rec := app.do(http.MethodPut, "/api/v1/settings/workers", body, app.sessions["sys"])
			// validate errors map to 422 (contract.IsValidation), malformed
			// JSON binding to 400; both are 4xx, never 5xx, and never resize.
			require.Contains(t, []int{http.StatusUnprocessableEntity, http.StatusBadRequest}, rec.Code,
				"body: %s", rec.Body.String())
			require.Equal(t, 1, resizer.slots["resolve"], "rejected plan must not resize")
		})
	}
}

// TestWorkerSettingsCurrentCoversRegistry keeps the import of pipeline
// honest: the fake resizer seeds every REGISTERED capability so the Current()
// snapshot covers the whole registry, matching production.
func TestWorkerSettingsCurrentCoversRegistry(t *testing.T) {
	resizer := newWorkersResizer()
	app := newWorkersApp(t, resizer)
	rec := app.do(http.MethodGet, "/api/v1/settings/workers", "", app.sessions["sys"])
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"port_scan":1`)
	require.Contains(t, rec.Body.String(), `"http_probe":1`)
}
