package api

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/service/contract"
)

// HTTPAuthUsers is the account-table surface the HTTP Basic gate verifies
// against. The console login and the gate therefore share one credential
// source (xlens_user), with no second password file or config secret.
type HTTPAuthUsers interface {
	CountUsers(context.Context) (int, error)
	BasicAuthPassword(context.Context, string, string) (bool, error)
}

// HTTPAuthGate protects the browser console and unauthenticated REST requests
// with an operator-managed HTTP Basic gate. Bearer-authenticated API and MCP
// requests continue to their existing gates because Basic and Bearer cannot
// share one Authorization header on the same request.
type HTTPAuthGate struct {
	settings contract.SettingsStore
	users    HTTPAuthUsers

	mu       sync.Mutex
	failures map[string]basicFailure
}

type basicFailure struct {
	windowStart time.Time
	count       int
	blockedTill time.Time
}

const (
	httpAuthSettingKey = "http_auth.enabled"
	httpAuthRealm      = "Restricted"
	basicFailLimit     = 20
	basicFailWindow    = time.Minute
	basicBlockDuration = time.Minute
	basicCredentialMax = 4096
)

func NewHTTPAuthGate(settings contract.SettingsStore, users HTTPAuthUsers) *HTTPAuthGate {
	return &HTTPAuthGate{
		settings: settings,
		users:    users,
		failures: make(map[string]basicFailure),
	}
}

// Enabled reads the console-managed switch. A nil settings store means the
// gate is unavailable and therefore disabled.
func (g *HTTPAuthGate) Enabled(ctx context.Context) (bool, error) {
	if g == nil || g.settings == nil {
		return false, nil
	}
	raw, set, err := g.settings.GetSetting(ctx, httpAuthSettingKey)
	if err != nil || !set {
		return false, err
	}
	return strings.EqualFold(strings.TrimSpace(raw), "true"), nil
}

// SetEnabled persists the gate switch.
func (g *HTTPAuthGate) SetEnabled(ctx context.Context, enabled bool) error {
	if g == nil || g.settings == nil {
		return fmt.Errorf("settings store is not configured")
	}
	value := "false"
	if enabled {
		value = "true"
	}
	return g.settings.SetSetting(ctx, httpAuthSettingKey, value)
}

// Middleware enforces the gate when enabled.
func (g *HTTPAuthGate) Middleware() gin.HandlerFunc {
	challenge := fmt.Sprintf("Basic realm=%q, charset=\"UTF-8\"", httpAuthRealm)
	return func(c *gin.Context) {
		enabled, err := g.Enabled(c.Request.Context())
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "HTTP authentication settings unavailable"})
			return
		}
		if !enabled || isMCPBearerRequest(c.Request) || isAPIBearerRequest(c.Request) {
			c.Next()
			return
		}
		users, err := g.users.CountUsers(c.Request.Context())
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "account system unavailable"})
			return
		}
		if users == 0 {
			// First-boot registration is unreachable behind a credential that
			// does not exist yet.
			c.Next()
			return
		}
		ip := c.ClientIP()
		if blocked, retry := g.blocked(ip, time.Now()); blocked {
			c.Header("Retry-After", fmt.Sprintf("%d", retry))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many HTTP authentication failures"})
			return
		}
		username, password, ok := parseBasicAuth(c.Request)
		if !ok {
			g.recordFailure(ip, time.Now())
			c.Header("WWW-Authenticate", challenge)
			c.Header("Cache-Control", "no-store")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "HTTP authentication required"})
			return
		}
		valid, err := g.users.BasicAuthPassword(c.Request.Context(), username, password)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "account system unavailable"})
			return
		}
		if !valid {
			g.recordFailure(ip, time.Now())
			c.Header("WWW-Authenticate", challenge)
			c.Header("Cache-Control", "no-store")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
			return
		}
		g.clearFailures(ip)
		c.Next()
	}
}

func parseBasicAuth(r *http.Request) (string, string, bool) {
	header := r.Header.Get("Authorization")
	if len(header) > basicCredentialMax || !strings.HasPrefix(strings.ToLower(header), "basic ") {
		return "", "", false
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(header[6:]))
	if err != nil {
		return "", "", false
	}
	username, password, ok := strings.Cut(string(decoded), ":")
	if !ok || username == "" || len(password) > basicCredentialMax {
		return "", "", false
	}
	return username, password, true
}

func (g *HTTPAuthGate) blocked(ip string, now time.Time) (bool, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	state, ok := g.failures[ip]
	if !ok || !state.blockedTill.After(now) {
		return false, 0
	}
	return true, int(time.Until(state.blockedTill).Seconds()) + 1
}

func (g *HTTPAuthGate) recordFailure(ip string, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	state := g.failures[ip]
	if state.windowStart.IsZero() || now.Sub(state.windowStart) >= basicFailWindow {
		state = basicFailure{windowStart: now}
	}
	state.count++
	if state.count >= basicFailLimit {
		state.blockedTill = now.Add(basicBlockDuration)
	}
	g.failures[ip] = state
	// Keep the failure map bounded on long-running deployments.
	if len(g.failures) > 4096 {
		for key, value := range g.failures {
			if now.Sub(value.windowStart) >= basicFailWindow*10 && value.blockedTill.Before(now) {
				delete(g.failures, key)
			}
		}
	}
}

func (g *HTTPAuthGate) clearFailures(ip string) {
	g.mu.Lock()
	delete(g.failures, ip)
	g.mu.Unlock()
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
