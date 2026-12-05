package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type httpAuthStatus struct {
	Enabled bool `json:"enabled"`
}

func (r *Router) getHTTPAuthSettings(c *gin.Context) {
	if r.httpAuth == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "HTTP authentication settings are not configured"})
		return
	}
	enabled, err := r.httpAuth.Enabled(c.Request.Context())
	response(c, httpAuthStatus{Enabled: enabled}, err, http.StatusOK)
}

func (r *Router) updateHTTPAuthSettings(c *gin.Context) {
	if r.httpAuth == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "HTTP authentication settings are not configured"})
		return
	}
	var req httpAuthStatus
	if !bind(c, &req) {
		return
	}
	if err := r.httpAuth.SetEnabled(c.Request.Context(), req.Enabled); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "http_auth_updated", "settings", "http_auth.enabled", map[bool]string{true: "enabled", false: "disabled"}[req.Enabled])
	response(c, req, nil, http.StatusOK)
}
