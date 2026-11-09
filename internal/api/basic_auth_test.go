package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/config"
)

func basicAuthTestRouter(cfg config.HTTPAuthConfig) *gin.Engine {
	r := gin.New()
	r.Use(HTTPBasicAuth(cfg))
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

func TestHTTPBasicAuthDisabled(t *testing.T) {
	r := basicAuthTestRouter(config.HTTPAuthConfig{})
	w := basicAuthRequest(r, http.MethodGet, "/login", "text/html", "", "")
	require.Equal(t, http.StatusOK, w.Code)
	require.Empty(t, w.Header().Get("WWW-Authenticate"))
}

func TestHTTPBasicAuthChallengeAndCredentials(t *testing.T) {
	r := basicAuthTestRouter(config.HTTPAuthConfig{Enabled: true, Username: "operator", Password: "secret", Realm: "Restricted"})

	w := basicAuthRequest(r, http.MethodGet, "/login", "text/html", "", "")
	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Equal(t, `Basic realm="Restricted", charset="UTF-8"`, w.Header().Get("WWW-Authenticate"))
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))

	w = basicAuthRequest(r, http.MethodGet, "/api/v1/auth/login", "application/json", "operator", "wrong")
	require.Equal(t, http.StatusUnauthorized, w.Code)

	w = basicAuthRequest(r, http.MethodGet, "/api/v1/auth/login", "application/json", "operator", "secret")
	require.Equal(t, http.StatusOK, w.Code)
}

func TestHTTPBasicAuthPreservesMCPBearerFlow(t *testing.T) {
	r := basicAuthTestRouter(config.HTTPAuthConfig{Enabled: true, Username: "operator", Password: "secret"})

	// JSON-RPC and event-stream requests continue to the existing Bearer gate.
	w := basicAuthRequest(r, http.MethodPost, "/mcp", "application/json", "", "")
	require.Equal(t, http.StatusOK, w.Code)
	w = basicAuthRequest(r, http.MethodGet, "/mcp", "text/event-stream", "", "")
	require.Equal(t, http.StatusOK, w.Code)
	// The six-tool core endpoint uses the same Bearer gate.
	w = basicAuthRequest(r, http.MethodPost, "/mcp/core", "application/json", "", "")
	require.Equal(t, http.StatusOK, w.Code)
	w = basicAuthRequest(r, http.MethodGet, "/mcp/core", "text/event-stream", "", "")
	require.Equal(t, http.StatusOK, w.Code)

	// A browser opening the SPA route still receives the Basic challenge.
	w = basicAuthRequest(r, http.MethodGet, "/mcp", "text/html,application/xhtml+xml", "", "")
	require.Equal(t, http.StatusUnauthorized, w.Code)
	w = basicAuthRequest(r, http.MethodGet, "/mcp", "text/html,application/xhtml+xml", "operator", "secret")
	require.Equal(t, http.StatusOK, w.Code)
}

func TestHTTPBasicAuthAllowsBearerAPIRequest(t *testing.T) {
	r := basicAuthTestRouter(config.HTTPAuthConfig{Enabled: true, Username: "operator", Password: "secret"})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer existing-session-token")
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, "the downstream REST Bearer gate must receive the request")
}

func TestHTTPBasicAuthRejectsIncompleteRuntimeConfig(t *testing.T) {
	r := basicAuthTestRouter(config.HTTPAuthConfig{Enabled: true, Username: "operator"})
	w := basicAuthRequest(r, http.MethodGet, "/", "text/html", "", "")
	require.Equal(t, http.StatusInternalServerError, w.Code)
}
