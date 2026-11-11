package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/config"
)

// HTTPBasicAuth protects the browser console and unauthenticated REST requests
// with an optional HTTP Basic authentication gate. Bearer-authenticated API
// and MCP requests continue to their existing gates because Basic and Bearer
// cannot share one Authorization header on the same request.
func HTTPBasicAuth(cfg config.HTTPAuthConfig) gin.HandlerFunc {
	realm := cfg.Realm
	if realm == "" {
		realm = "Restricted"
	}
	challenge := fmt.Sprintf("Basic realm=%q, charset=\"UTF-8\"", realm)
	return func(c *gin.Context) {
		if !cfg.Enabled || isMCPBearerRequest(c.Request) || isAPIBearerRequest(c.Request) ||
			strings.HasPrefix(c.Request.URL.Path, "/api/v1/webhooks/wps/") {
			c.Next()
			return
		}
		if cfg.Username == "" || cfg.Password == "" {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "HTTP Basic Auth is not configured"})
			return
		}
		username, password, ok := c.Request.BasicAuth()
		if !ok || !secretEqual(username, cfg.Username) || !secretEqual(password, cfg.Password) {
			c.Header("WWW-Authenticate", challenge)
			c.Header("Cache-Control", "no-store")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "HTTP authentication required"})
			return
		}
		c.Next()
	}
}

func secretEqual(got, want string) bool {
	gotHash := sha256.Sum256([]byte(got))
	wantHash := sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(gotHash[:], wantHash[:]) == 1
}

func isMCPBearerRequest(r *http.Request) bool {
	if r.URL.Path != "/mcp" && r.URL.Path != "/mcp/core" {
		return false
	}
	accept := r.Header.Get("Accept")
	browserNavigation := r.Method == http.MethodGet && strings.Contains(accept, "text/html") && !strings.Contains(accept, "text/event-stream")
	return !browserNavigation
}

func isAPIBearerRequest(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/") && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ")
}
