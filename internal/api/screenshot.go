package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (r *Router) captureScreenshot(c *gin.Context) {
	if r.svc.Screenshots == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "screenshot service not configured"})
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		AssetID   string `json:"asset_id"`
		FullPage  bool   `json:"full_page"`
	}
	if !bind(c, &req) {
		return
	}
	result, err := r.svc.Screenshots.Capture(c.Request.Context(), req.ProjectID, req.AssetID, req.FullPage)
	if err == nil {
		r.recordAudit(c, "screenshot_created", "asset", req.AssetID, "")
	}
	response(c, result, err, http.StatusCreated)
}

func (r *Router) getAssetScreenshot(c *gin.Context) {
	if r.svc.Screenshots == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "screenshot service not configured"})
		return
	}
	path, err := r.svc.Screenshots.Path(c.Request.Context(), c.Param("id"))
	if err != nil {
		mapError(c, err)
		return
	}
	c.Header("Content-Type", "image/png")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.File(path)
}
