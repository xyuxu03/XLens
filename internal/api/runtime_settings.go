package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/service"
)

func (r *Router) getScanRuntimeConfig(c *gin.Context) {
	if r.svc.RuntimeConfig == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "settings store not configured"})
		return
	}
	cfg, err := r.svc.RuntimeConfig.Config(c.Request.Context())
	response(c, cfg, err, http.StatusOK)
}

func (r *Router) updateScanRuntimeConfig(c *gin.Context) {
	if r.svc.RuntimeConfig == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "settings store not configured"})
		return
	}
	var cfg service.RuntimeConfig
	if !bind(c, &cfg) {
		return
	}
	if err := r.svc.RuntimeConfig.Update(c.Request.Context(), cfg); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "scan_runtime_config_updated", "settings", "scan.runtime", "")
	response(c, cfg, nil, http.StatusOK)
}
