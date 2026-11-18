package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/platform"
)

// listProxies returns the outbound-proxy pool (any authenticated principal:
// project creation exposes the selection, viewers included).
func (r *Router) listProxies(c *gin.Context) {
	if r.svc.Proxies == nil {
		response(c, gin.H{"error": "proxy pool unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	ps, err := r.svc.Proxies.List(c.Request.Context())
	if err == nil && secretHidden(c) {
		response(c, gin.H{"proxies": viewerProxies(ps)}, nil, http.StatusOK)
		return
	}
	response(c, gin.H{"proxies": ps}, err, http.StatusOK)
}

// getProxy returns one pool entry by id.
func (r *Router) getProxy(c *gin.Context) {
	if r.svc.Proxies == nil {
		response(c, gin.H{"error": "proxy pool unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	p, err := r.svc.Proxies.Get(c.Request.Context(), c.Param("id"))
	if err == nil && secretHidden(c) {
		response(c, viewerProxy(p), nil, http.StatusOK)
		return
	}
	response(c, p, err, http.StatusOK)
}

// createProxy adds a pool entry (admin).
func (r *Router) createProxy(c *gin.Context) {
	if r.svc.Proxies == nil {
		response(c, gin.H{"error": "proxy pool unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	var req platform.CreateProxyRequest
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Proxies.Create(c.Request.Context(), req)
	response(c, p, err, http.StatusCreated)
}

// updateProxy replaces a pool entry's definition (admin).
func (r *Router) updateProxy(c *gin.Context) {
	if r.svc.Proxies == nil {
		response(c, gin.H{"error": "proxy pool unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	var req platform.CreateProxyRequest
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Proxies.Update(c.Request.Context(), c.Param("id"), req)
	response(c, p, err, http.StatusOK)
}

// deleteProxy removes a pool entry (admin); refuses while a project still
// selects it.
func (r *Router) deleteProxy(c *gin.Context) {
	if r.svc.Proxies == nil {
		response(c, gin.H{"error": "proxy pool unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	if err := r.svc.Proxies.Delete(c.Request.Context(), c.Param("id")); err != nil {
		mapError(c, err)
		return
	}
	c.JSON(http.StatusNoContent, nil)
}

// getDefaultProxy returns the platform default proxy view.
func (r *Router) getDefaultProxy(c *gin.Context) {
	if r.svc.Proxies == nil {
		response(c, gin.H{"error": "proxy pool unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	v, err := r.svc.Proxies.Default(c.Request.Context())
	if err == nil && secretHidden(c) {
		response(c, viewerDefaultProxy(v), nil, http.StatusOK)
		return
	}
	response(c, v, err, http.StatusOK)
}

// setDefaultProxy sets ("" clears) the platform default proxy (admin).
func (r *Router) setDefaultProxy(c *gin.Context) {
	if r.svc.Proxies == nil {
		response(c, gin.H{"error": "proxy pool unavailable"}, nil, http.StatusServiceUnavailable)
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if !bind(c, &req) {
		return
	}
	v, err := r.svc.Proxies.SetDefault(c.Request.Context(), req.ID)
	response(c, v, err, http.StatusOK)
}
