package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/enrich/github"
	"github.com/xyuxu/xlens/internal/service/platform"
)

// githubSearch searches public GitHub code for leaked assets. A token is
// required by GitHub for code search; an absent token is reported as 503.
func (r *Router) githubSearch(c *gin.Context) {
	if r.svc.GitHub == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "GitHub search is not configured"})
		return
	}
	query := strings.TrimSpace(c.Query("q"))
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "q is required"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	res, err := r.svc.GitHub.Search(ctx, query, intQuery(c, "limit", 30))
	if errors.Is(err, github.ErrNotConfigured) {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "GitHub Token 未配置",
			"hint":  "在 config.yaml 设置 enrich.github.token 或环境变量 GITHUB_TOKEN",
		})
		return
	}
	response(c, res, err, http.StatusOK)
}

func (r *Router) githubStatus(c *gin.Context) {
	configured := r.svc.GitHub != nil && r.svc.GitHub.Configured()
	c.JSON(http.StatusOK, gin.H{"configured": configured})
}

// cveSearch queries the free NVD CVE database.
func (r *Router) cveSearch(c *gin.Context) {
	if r.svc.CVE == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "CVE search is not configured"})
		return
	}
	query := strings.TrimSpace(c.Query("q"))
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "q is required"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	res, err := r.svc.CVE.Search(ctx, query, intQuery(c, "limit", 30))
	response(c, res, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Scheduled intelligence monitors
// ---------------------------------------------------------------------------

func (r *Router) intelMonitorsConfigured(c *gin.Context) bool {
	if r.svc.IntelMonitors == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "intel monitors are not configured"})
		return false
	}
	return true
}

func (r *Router) listIntelMonitors(c *gin.Context) {
	if !r.intelMonitorsConfigured(c) {
		return
	}
	items, err := r.svc.IntelMonitors.List(c.Request.Context())
	response(c, gin.H{"items": items}, err, http.StatusOK)
}

func (r *Router) createIntelMonitor(c *gin.Context) {
	if !r.intelMonitorsConfigured(c) {
		return
	}
	var req platform.IntelMonitorRequest
	if !bind(c, &req) {
		return
	}
	m, err := r.svc.IntelMonitors.Create(c.Request.Context(), req)
	response(c, m, err, http.StatusCreated)
}

func (r *Router) getIntelMonitor(c *gin.Context) {
	if !r.intelMonitorsConfigured(c) {
		return
	}
	m, err := r.svc.IntelMonitors.Get(c.Request.Context(), c.Param("id"))
	response(c, m, err, http.StatusOK)
}

func (r *Router) updateIntelMonitor(c *gin.Context) {
	if !r.intelMonitorsConfigured(c) {
		return
	}
	var req platform.IntelMonitorRequest
	if !bind(c, &req) {
		return
	}
	m, err := r.svc.IntelMonitors.Update(c.Request.Context(), c.Param("id"), req)
	response(c, m, err, http.StatusOK)
}

func (r *Router) deleteIntelMonitor(c *gin.Context) {
	if !r.intelMonitorsConfigured(c) {
		return
	}
	response(c, nil, r.svc.IntelMonitors.Delete(c.Request.Context(), c.Param("id")), http.StatusNoContent)
}

func (r *Router) enableIntelMonitor(c *gin.Context) {
	if !r.intelMonitorsConfigured(c) {
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !bind(c, &req) {
		return
	}
	m, err := r.svc.IntelMonitors.SetEnabled(c.Request.Context(), c.Param("id"), req.Enabled)
	response(c, m, err, http.StatusOK)
}

func (r *Router) runIntelMonitor(c *gin.Context) {
	if !r.intelMonitorsConfigured(c) {
		return
	}
	run, err := r.svc.IntelMonitors.RunNow(c.Request.Context(), c.Param("id"))
	response(c, run, err, http.StatusOK)
}

func (r *Router) intelMonitorResults(c *gin.Context) {
	if !r.intelMonitorsConfigured(c) {
		return
	}
	view, err := r.svc.IntelMonitors.Results(c.Request.Context(), c.Param("id"))
	response(c, view, err, http.StatusOK)
}
