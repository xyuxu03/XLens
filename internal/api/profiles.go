package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (r *Router) domainProfile(c *gin.Context) {
	p, err := r.svc.Profiles.DomainProfile(c.Request.Context(), r.resolvePID(c), c.Query("root"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

func (r *Router) ipProfile(c *gin.Context) {
	p, err := r.svc.Profiles.IPProfile(c.Request.Context(), r.resolvePID(c), c.Query("ip"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

func (r *Router) cidrProfile(c *gin.Context) {
	p, err := r.svc.Profiles.CIDRProfile(c.Request.Context(), r.resolvePID(c), c.Query("cidr"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

func (r *Router) webappProfile(c *gin.Context) {
	p, err := r.svc.Profiles.WebAppProfile(c.Request.Context(), r.resolvePID(c), c.Query("origin"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

func (r *Router) serviceProfile(c *gin.Context) {
	p, err := r.svc.Profiles.ServiceProfile(c.Request.Context(), r.resolvePID(c), c.Query("service"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------
