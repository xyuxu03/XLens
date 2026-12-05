package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type gateSettings map[string]string

func (g gateSettings) GetSetting(_ context.Context, key string) (string, bool, error) {
	value, ok := g[key]
	return value, ok, nil
}
func (g gateSettings) SetSetting(_ context.Context, key, value string) error {
	g[key] = value
	return nil
}
func (g gateSettings) DeleteSetting(_ context.Context, key string) error {
	delete(g, key)
	return nil
}

type gateUsers struct {
	count     int
	usernames map[string]string
}

func (u gateUsers) CountUsers(context.Context) (int, error) { return u.count, nil }
func (u gateUsers) BasicAuthPassword(_ context.Context, username, password string) (bool, error) {
	want, ok := u.usernames[username]
	return ok && want == password, nil
}

func basicAuthTestRouter(gate *HTTPAuthGate) *gin.Engine {
	r := gin.New()
	r.Use(gate.Middleware())
	r.Any("/*path", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	return r
}

func basicAuthRequest(r *gin.Engine, method, path, accept, username, password string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Accept", accept)
	if username != "" || password != "" {
		req.SetBasicAuth(username, password)
	}
	r.ServeHTTP(w, req)
	return w
}

func TestHTTPAuthGateDisabled(t *testing.T) {
	r := basicAuthTestRouter(NewHTTPAuthGate(gateSettings{}, gateUsers{count: 1}))
	w := basicAuthRequest(r, http.MethodGet, "/login", "text/html", "", "")
	require.Equal(t, http.StatusOK, w.Code)
	require.Empty(t, w.Header().Get("WWW-Authenticate"))
}

func TestHTTPAuthGateFirstBootStaysOpen(t *testing.T) {
	settings := gateSettings{httpAuthSettingKey: "true"}
	r := basicAuthTestRouter(NewHTTPAuthGate(settings, gateUsers{count: 0}))
	w := basicAuthRequest(r, http.MethodGet, "/login", "text/html", "", "")
	require.Equal(t, http.StatusOK, w.Code)
}

func TestHTTPAuthGateChallengeAndCredentials(t *testing.T) {
	settings := gateSettings{httpAuthSettingKey: "true"}
	users := gateUsers{count: 1, usernames: map[string]string{"operator": "secret"}}
	gate := NewHTTPAuthGate(settings, users)
	r := basicAuthTestRouter(gate)

	w := basicAuthRequest(r, http.MethodGet, "/login", "text/html", "", "")
	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Equal(t, `Basic realm="Restricted", charset="UTF-8"`, w.Header().Get("WWW-Authenticate"))
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))

	w = basicAuthRequest(r, http.MethodGet, "/api/v1/auth/login", "application/json", "operator", "wrong")
	require.Equal(t, http.StatusUnauthorized, w.Code)

	w = basicAuthRequest(r, http.MethodGet, "/api/v1/auth/login", "application/json", "operator", "secret")
	require.Equal(t, http.StatusOK, w.Code)
}

func TestHTTPAuthGatePreservesBearerFlows(t *testing.T) {
	settings := gateSettings{httpAuthSettingKey: "true"}
	users := gateUsers{count: 1, usernames: map[string]string{"operator": "secret"}}
	r := basicAuthTestRouter(NewHTTPAuthGate(settings, users))

	w := basicAuthRequest(r, http.MethodPost, "/mcp", "application/json", "", "")
	require.Equal(t, http.StatusOK, w.Code)
	w = basicAuthRequest(r, http.MethodGet, "/mcp", "text/event-stream", "", "")
	require.Equal(t, http.StatusOK, w.Code)

	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer token")
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	// A browser navigation still receives the Basic challenge.
	w = basicAuthRequest(r, http.MethodGet, "/mcp", "text/html,application/xhtml+xml", "", "")
	require.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHTTPAuthGateBlocksRepeatedFailures(t *testing.T) {
	settings := gateSettings{httpAuthSettingKey: "true"}
	users := gateUsers{count: 1, usernames: map[string]string{"operator": "secret"}}
	r := basicAuthTestRouter(NewHTTPAuthGate(settings, users))

	for i := 0; i < basicFailLimit; i++ {
		w := basicAuthRequest(r, http.MethodGet, "/login", "text/html", "operator", "wrong")
		require.Equal(t, http.StatusUnauthorized, w.Code)
	}
	w := basicAuthRequest(r, http.MethodGet, "/login", "text/html", "operator", "secret")
	require.Equal(t, http.StatusTooManyRequests, w.Code)
}

func TestHTTPAuthSettingsToggle(t *testing.T) {
	settings := gateSettings{}
	gate := NewHTTPAuthGate(settings, gateUsers{count: 1})
	require.NoError(t, gate.SetEnabled(context.Background(), true))
	enabled, err := gate.Enabled(context.Background())
	require.NoError(t, err)
	require.True(t, enabled)
	require.NoError(t, gate.SetEnabled(context.Background(), false))
	enabled, err = gate.Enabled(context.Background())
	require.NoError(t, err)
	require.False(t, enabled)
}
