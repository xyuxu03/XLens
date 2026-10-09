package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/service"
)

// getCaptureConfig reports the traffic-capture proxy config + live status
// (ADR 0012; the config is console-managed — formerly yaml proxy.capture_*).
func (r *Router) getCaptureConfig(c *gin.Context) {
	c.JSON(http.StatusOK, r.svc.Capture.Config(c.Request.Context()))
}

// setCaptureConfig persists and applies the capture config live (admin):
// enable starts the MITM listener, disable stops it, listen/project changes
// restart it.
func (r *Router) setCaptureConfig(c *gin.Context) {
	var req service.SetCaptureConfigRequest
	if !bind(c, &req) {
		return
	}
	v, err := r.svc.Capture.SetConfig(c.Request.Context(), req)
	response(c, v, err, http.StatusOK)
}
