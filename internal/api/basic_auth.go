package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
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

	// The settings switch is cached in memory: middleware runs on every
	// request (including static assets), so reading PostgreSQL on each request
	// turned a transient DB error or client abort into an intermittent 503.
	// SetEnabled refreshes the cache after a successful write. Single-process
	// XLens is the supported deployment; a multi-instance deployment would
	// need an explicit refresh path.
	settingsMu    sync.Mutex
	enabled       atomic.Bool
	enabledLoaded atomic.Bool
	hasUsers      atomic.Bool

	mu       sync.Mutex
	failures map[string]basicFailure
	// verifiedBasic caches successful Basic credentials for a short fixed TTL.
	// Argon2id verification (64 MiB) on every static asset/API request made
	// browser page loads sluggish; hashing the credential keeps plaintext out
	// of the cache while preserving the bearer/console account path.
	verifiedBasic map[[32]byte]time.Time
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
	basicVerifiedTTL   = time.Minute
)

func NewHTTPAuthGate(settings contract.SettingsStore, users HTTPAuthUsers) *HTTPAuthGate {
	return &HTTPAuthGate{
		settings:      settings,
		users:         users,
		failures:      make(map[string]basicFailure),
		verifiedBasic: make(map[[32]byte]time.Time),
	}
}

// Enabled reads the console-managed switch, caching the first successful
// read for the lifetime of the process. A nil settings store means the gate is
// unavailable and therefore disabled.
func (g *HTTPAuthGate) Enabled(ctx context.Context) (bool, error) {
	if g == nil || g.settings == nil {
		return false, nil
	}
	if g.enabledLoaded.Load() {
		return g.enabled.Load(), nil
	}
	g.settingsMu.Lock()
	defer g.settingsMu.Unlock()
	if g.enabledLoaded.Load() {
		return g.enabled.Load(), nil
	}
	raw, set, err := g.settings.GetSetting(ctx, httpAuthSettingKey)
	if err != nil {
		return false, err
	}
	enabled := set && strings.EqualFold(strings.TrimSpace(raw), "true")
	g.enabled.Store(enabled)
	g.enabledLoaded.Store(true)
	return enabled, nil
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
	g.settingsMu.Lock()
	defer g.settingsMu.Unlock()
	if err := g.settings.SetSetting(ctx, httpAuthSettingKey, value); err != nil {
		return err
	}
	g.enabled.Store(enabled)
	g.enabledLoaded.Store(true)
	return nil
}

// Middleware enforces the gate when enabled.
func (g *HTTPAuthGate) Middleware() gin.HandlerFunc {
	challenge := fmt.Sprintf("Basic realm=%q, charset=\"UTF-8\"", httpAuthRealm)
	return func(c *gin.Context) {
		// Bearer-authenticated MCP and REST requests have their own gates and
		// must never touch the Basic settings/account tables.
		if isMCPBearerRequest(c.Request) || isAPIBearerRequest(c.Request) {
			c.Next()
			return
		}
		ctx := c.Request.Context()
		enabled, err := g.Enabled(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				c.Abort()
				return
			}
			slog.Warn("http auth settings read failed", "err", err)
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "HTTP authentication settings unavailable"})
			return
		}
		if !enabled {
			c.Next()
			return
		}
		if !g.hasUsers.Load() {
			users, err := g.users.CountUsers(ctx)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					c.Abort()
					return
				}
				slog.Warn("http auth account count failed", "err", err)
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "account system unavailable"})
				return
			}
			if users == 0 {
				// First-boot registration is unreachable behind a credential that
				// does not exist yet.
				c.Next()
				return
			}
			// Once the bootstrap account exists it cannot be removed by the
			// protected system_admin rules; keep the hot path DB-free.
			g.hasUsers.Store(true)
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
		now := time.Now()
		cacheKey := sha256.Sum256([]byte(username + "\x00" + password))
		if g.verifiedCredential(cacheKey, now) {
			g.clearFailures(ip)
			c.Next()
			return
		}
		valid, err := g.users.BasicAuthPassword(ctx, username, password)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				c.Abort()
				return
			}
			slog.Warn("http auth credential check failed", "err", err)
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "account system unavailable"})
			return
		}
		if !valid {
			g.recordFailure(ip, now)
			c.Header("WWW-Authenticate", challenge)
			c.Header("Cache-Control", "no-store")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
			return
		}
		g.rememberVerified(cacheKey, now)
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

func (g *HTTPAuthGate) verifiedCredential(key [32]byte, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	expires, ok := g.verifiedBasic[key]
	if !ok {
		return false
	}
	if !expires.After(now) {
		delete(g.verifiedBasic, key)
		return false
	}
	return true
}

func (g *HTTPAuthGate) rememberVerified(key [32]byte, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.verifiedBasic) > 1024 {
		for k, expires := range g.verifiedBasic {
			if !expires.After(now) {
				delete(g.verifiedBasic, k)
			}
		}
	}
	// Fixed expiry (not sliding) limits how long an old password can stay
	// cached after an operator changes it.
	g.verifiedBasic[key] = now.Add(basicVerifiedTTL)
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
