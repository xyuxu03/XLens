package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (r *Router) systemReady(c *gin.Context) bool {
	if r.svc.System == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "system service not configured"})
		return false
	}
	return true
}

func (r *Router) systemHealth(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	health, err := r.svc.System.Health(c.Request.Context())
	response(c, health, err, http.StatusOK)
}

func (r *Router) systemVersion(c *gin.Context) {
	if !r.systemReady(c) {
		return
	}
	version, err := r.svc.System.Version(c.Request.Context())
	response(c, version, err, http.StatusOK)
}
