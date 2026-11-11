package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/enrich/github"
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
			"hint":  "在 xlens.yaml 设置 enrich.github.token 或环境变量 GITHUB_TOKEN",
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
