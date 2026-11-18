package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
)

func requestBase(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if p := c.GetHeader("X-Forwarded-Proto"); p != "" {
		scheme = p
	}
	host := c.Request.Host
	if p := c.GetHeader("X-Forwarded-Host"); p != "" {
		host = p
	}
	return scheme + "://" + host
}

func opencodeSnippet(url, token string) string {
	return "{\n" +
		"  \"mcp\": {\n" +
		"    \"xlens\": {\n" +
		"      \"type\": \"remote\",\n" +
		"      \"url\": \"" + url + "\",\n" +
		"      \"headers\": { \"Authorization\": \"Bearer " + token + "\" }\n" +
		"    }\n" +
		"  }\n" +
		"}"
}

// ---------------------------------------------------------------------------
// Projects
// ---------------------------------------------------------------------------

func bind(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return false
	}
	return true
}

func response(c *gin.Context, body any, err error, okStatus int) {
	if err != nil {
		mapError(c, err)
		return
	}
	if body == nil && okStatus == http.StatusNoContent {
		c.Status(http.StatusNoContent)
		return
	}
	c.JSON(okStatus, body)
}

func mapError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	case errors.Is(err, user.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
	case errors.Is(err, user.ErrMCPTokenNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "mcp token not found"})
	case errors.Is(err, model.ErrConflict), errors.Is(err, user.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": "conflict"})
	case errors.Is(err, model.ErrInvalidState):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, auth.ErrProtected):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case contract.IsValidation(err), auth.IsBadRequest(err):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
	default:
		slog.Error("API request failed", "method", c.Request.Method, "path", c.Request.URL.Path, "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error", "code": "internal_error"})
	}
}

func intQuery(c *gin.Context, name string, def int) int {
	if v := c.Query(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func int64Query(c *gin.Context, name string, def int64) int64 {
	if v := c.Query(name); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return def
}

func parseBoolQuery(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true":
		return true, true
	case "0", "false":
		return false, true
	default:
		return false, false
	}
}

// boundedIntQuery rejects malformed and unbounded pagination instead of
// silently turning it into a different (possibly unlimited) query.
func boundedIntQuery(c *gin.Context, name string, def, min, max int) (int, bool) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min || (max > 0 && n > max) {
		c.JSON(http.StatusBadRequest, gin.H{"error": name + " must be an integer between " + strconv.Itoa(min) + " and " + strconv.Itoa(max)})
		return 0, false
	}
	return n, true
}

func nonNegativeInt64Query(c *gin.Context, name string, def int64) (int64, bool) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return def, true
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": name + " must be a non-negative integer"})
		return 0, false
	}
	return n, true
}

// checkedTimeQuery accepts the same formats as timeQuery but distinguishes an
// omitted value from a malformed one.
func checkedTimeQuery(c *gin.Context, name string) (*time.Time, bool) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return nil, true
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t, true
	}
	if strings.HasSuffix(raw, "d") {
		if n, err := strconv.Atoi(strings.TrimSuffix(raw, "d")); err == nil && n > 0 {
			t := time.Now().Add(-time.Duration(n) * 24 * time.Hour)
			return &t, true
		}
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		t := time.Now().Add(-d)
		return &t, true
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": name + " must be RFC3339, a positive duration, or days (for example 7d)"})
	return nil, false
}
