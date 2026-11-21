package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAttemptLimiterBlocksAfterMaxFailures(t *testing.T) {
	l := &attemptLimiter{entries: map[string]*attemptEntry{}, max: 3, window: time.Minute, lockout: 5 * time.Minute}
	key := "203.0.113.1|alice"
	for i := 0; i < 2; i++ {
		l.fail(key)
		_, blocked := l.blocked(key)
		require.False(t, blocked)
	}
	l.fail(key)
	_, blocked := l.blocked(key)
	require.True(t, blocked, "third failure locks the account")

	l.reset(key)
	_, blocked = l.blocked(key)
	require.False(t, blocked)
}

func TestRateKeyCompositeIPAndUserName(t *testing.T) {
	gin.SetMode(gin.TestMode)
	keyFor := func(body, ip string) string {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(body))
		ctx.Request.RemoteAddr = ip
		return rateKey(ctx)
	}
	// Same IP + same username (case-insensitive) → same key.
	aliceA := keyFor(`{"userName":"Alice"}`, "203.0.113.1:1")
	aliceB := keyFor(`{"userName":"alice"}`, "203.0.113.1:1")
	require.Equal(t, aliceA, aliceB, "same IP + same username (case-insensitive) → same key")
	// Different IP + same username → different key (prevents cross-IP lockout).
	aliceC := keyFor(`{"userName":"alice"}`, "203.0.113.2:1")
	require.NotEqual(t, aliceA, aliceC, "different IP + same username → different key (no cross-IP lockout)")
	// Same IP + different username → different key (per-user isolation).
	bob := keyFor(`{"userName":"bob"}`, "203.0.113.1:1")
	require.NotEqual(t, aliceA, bob, "same IP + different username → different key")
}

func TestLoginRateLimitMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/login", LoginRateLimit(), func(c *gin.Context) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "bad credentials"})
	})

	call := func() int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"userName":"alice","password":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "203.0.113.7:1"
		r.ServeHTTP(w, req)
		return w.Code
	}

	for i := 0; i < 10; i++ {
		require.Equal(t, http.StatusUnauthorized, call(), "attempt %d", i+1)
	}
	require.Equal(t, http.StatusTooManyRequests, call(), "11th attempt is locked out")

	// A different account is unaffected.
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"username":"bob","password":"x"}`))
	req.RemoteAddr = "203.0.113.7:1"
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusUnauthorized, w.Code)
}
