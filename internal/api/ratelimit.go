package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// LoginRateLimit bounds credential-stuffing/brute-force attempts on the open
// auth endpoints (audit P1-2). It keys on the submitted account name (robust
// against spoofable X-Forwarded-For) and falls back to the client IP. A
// successful attempt clears the counter; failures accrue and trigger a
// temporary lockout.
func LoginRateLimit() gin.HandlerFunc {
	const (
		maxFailures = 10
		window      = 5 * time.Minute
		lockout     = 5 * time.Minute
	)
	l := &attemptLimiter{entries: map[string]*attemptEntry{}, max: maxFailures, window: window, lockout: lockout}
	return func(c *gin.Context) {
		key := rateKey(c)
		if until, blocked := l.blocked(key); blocked {
			retry := int(time.Until(until).Seconds())
			if retry < 1 {
				retry = 1
			}
			c.Header("Retry-After", strconv.Itoa(retry))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many attempts, try again later"})
			return
		}
		c.Next()
		if c.Writer.Status() == http.StatusOK {
			l.reset(key)
			return
		}
		if c.Writer.Status() == http.StatusUnauthorized || c.Writer.Status() == http.StatusUnprocessableEntity {
			l.fail(key)
		}
	}
}

// rateKey returns a composite key of client IP + submitted account name.
// Keying on the account name alone let an attacker lock out a known admin
// from any IP by submitting wrong passwords; keying on IP alone is spoofable
// via X-Forwarded-For. The composite key bounds the attacker to one lockout
// per IP+username pair, so they cannot lock out a user from other IPs and a
// single IP cannot lock out every user.
func rateKey(c *gin.Context) string {
	ip := c.ClientIP()
	user := ""
	if c.Request.Body != nil {
		b, _ := io.ReadAll(io.LimitReader(c.Request.Body, 64<<10))
		c.Request.Body = io.NopCloser(bytes.NewReader(b))
		var body struct {
			UserName string `json:"userName"`
			Username string `json:"username"`
			Email    string `json:"email"`
		}
		if err := json.Unmarshal(b, &body); err == nil {
			if u := strings.ToLower(strings.TrimSpace(body.UserName)); u != "" {
				user = u
			} else if u := strings.ToLower(strings.TrimSpace(body.Username)); u != "" {
				user = u
			} else if e := strings.ToLower(strings.TrimSpace(body.Email)); e != "" {
				user = e
			}
		}
	}
	if user != "" {
		return ip + "|" + user
	}
	return ip
}

type attemptEntry struct {
	count       int
	windowStart time.Time
	blockedTill time.Time
}

type attemptLimiter struct {
	mu      sync.Mutex
	entries map[string]*attemptEntry
	max     int
	window  time.Duration
	lockout time.Duration
	lastGC  time.Time
}

func (l *attemptLimiter) blocked(key string) (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gcLocked()
	e, ok := l.entries[key]
	if !ok {
		return time.Time{}, false
	}
	if time.Now().Before(e.blockedTill) {
		return e.blockedTill, true
	}
	return time.Time{}, false
}

func (l *attemptLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	e, ok := l.entries[key]
	if !ok || now.Sub(e.windowStart) > l.window {
		e = &attemptEntry{windowStart: now}
		l.entries[key] = e
	}
	e.count++
	if e.count >= l.max {
		e.blockedTill = now.Add(l.lockout)
		e.count = 0
		e.windowStart = now
	}
}

func (l *attemptLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// gcLocked drops entries idle beyond the lockout window (bounded memory).
func (l *attemptLimiter) gcLocked() {
	now := time.Now()
	if now.Sub(l.lastGC) < time.Minute {
		return
	}
	l.lastGC = now
	for k, e := range l.entries {
		if now.After(e.blockedTill) && now.Sub(e.windowStart) > l.window {
			delete(l.entries, k)
		}
	}
}
