package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// getProxySettings returns the effective global outbound proxy: the runtime
// override (DB) when set, else the yaml value — with its source so the
// console can show what the override is shadowing.
func (r *Router) getProxySettings(c *gin.Context) {
	if r.svc.Settings == nil {
		response(c, gin.H{"error": "settings store unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	v, err := r.svc.Settings.Proxy(c.Request.Context())
	response(c, v, err, http.StatusOK)
}

// setProxySettings stores the override. An empty url is a valid override
// meaning "direct egress" (shadows a yaml proxy); DELETE resumes the yaml.
func (r *Router) setProxySettings(c *gin.Context) {
	if r.svc.Settings == nil {
		response(c, gin.H{"error": "settings store unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if !bind(c, &req) {
		return
	}
	v, err := r.svc.Settings.SetProxy(c.Request.Context(), strings.TrimSpace(req.URL))
	response(c, v, err, http.StatusOK)
}

// clearProxySettings removes the override; the yaml value resumes.
func (r *Router) clearProxySettings(c *gin.Context) {
	if r.svc.Settings == nil {
		response(c, gin.H{"error": "settings store unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	v, err := r.svc.Settings.ClearProxy(c.Request.Context())
	response(c, v, err, http.StatusOK)
}
