package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/enrich/icp"
)

// queryICP looks up MIIT ICP filings for a domain. It is intentionally a
// single-value lookup: the official registry is rate-limited, so bulk use
// should go through the cache and be spaced by the caller.
func (r *Router) queryICP(c *gin.Context) {
	if r.svc.ICPLookup == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "ICP lookup is disabled"})
		return
	}
	keyword := strings.TrimSpace(c.Query("domain"))
	if keyword == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "domain is required"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 150*time.Second)
	defer cancel()
	res, err := r.svc.ICPLookup.Query(ctx, keyword)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, res)
	case errors.Is(err, icp.ErrBlocked):
		cooldown := r.svc.ICPLookup.Cooldown()
		if cooldown > 0 {
			c.Header("Retry-After", strconv.Itoa(int(cooldown.Seconds())+1))
		}
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error":               "工信部接口限流或拦截，请稍后再试",
			"detail":              err.Error(),
			"retry_after_seconds": int(cooldown.Seconds()),
		})
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		c.JSON(http.StatusGatewayTimeout, gin.H{"error": "ICP 查询超时", "detail": err.Error()})
	default:
		c.JSON(http.StatusBadGateway, gin.H{"error": "ICP 查询失败", "detail": err.Error()})
	}
}
