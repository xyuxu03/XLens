package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/scanner/model"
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

// getAssetScreenshot serves the latest capture for an asset. "没有截图" is a
// normal state for never-captured assets, so a missing file is 204 rather than
// a 404 error body — the asset drawer polls this endpoint on open, and a 404
// would surface as a red error toast every time.
func (r *Router) getAssetScreenshot(c *gin.Context) {
	if r.svc.Screenshots == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "screenshot service not configured"})
		return
	}
	path, err := r.svc.Screenshots.Path(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			c.Status(http.StatusNoContent)
			return
		}
		mapError(c, err)
		return
	}
	c.Header("Content-Type", "image/png")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.File(path)
}
