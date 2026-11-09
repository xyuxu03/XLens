package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/core/cdn"
)

func (r *Router) cdnReady(c *gin.Context) bool {
	if r.svc.CDNs == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "CDN rule store not configured"})
		return false
	}
	return true
}

func (r *Router) listCDNRules(c *gin.Context) {
	if !r.cdnReady(c) {
		return
	}
	rules, err := r.svc.CDNs.List(c.Request.Context())
	response(c, gin.H{"items": rules, "total": len(rules)}, err, http.StatusOK)
}

func (r *Router) getCDNRule(c *gin.Context) {
	if !r.cdnReady(c) {
		return
	}
	rule, err := r.svc.CDNs.Get(c.Request.Context(), c.Param("id"))
	response(c, rule, err, http.StatusOK)
}

func (r *Router) createCDNRule(c *gin.Context) {
	if !r.cdnReady(c) {
		return
	}
	var rule cdn.Rule
	if !bind(c, &rule) {
		return
	}
	rule.ID = ""
	if err := r.svc.CDNs.Create(c.Request.Context(), &rule); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "cdn_rule_created", "cdn_rule", rule.ID, rule.Provider)
	response(c, rule, nil, http.StatusCreated)
}

func (r *Router) updateCDNRule(c *gin.Context) {
	if !r.cdnReady(c) {
		return
	}
	var rule cdn.Rule
	if !bind(c, &rule) {
		return
	}
	rule.ID = c.Param("id")
	if err := r.svc.CDNs.Update(c.Request.Context(), &rule); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "cdn_rule_updated", "cdn_rule", rule.ID, rule.Provider)
	response(c, rule, nil, http.StatusOK)
}

func (r *Router) deleteCDNRules(c *gin.Context) {
	if !r.cdnReady(c) {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if !bind(c, &req) {
		return
	}
	n, err := r.svc.CDNs.Delete(c.Request.Context(), req.IDs)
	if err == nil {
		r.recordAudit(c, "cdn_rule_deleted", "cdn_rule", "", "batch")
	}
	response(c, gin.H{"deleted": n}, err, http.StatusOK)
}

func (r *Router) deleteCDNRule(c *gin.Context) {
	if !r.cdnReady(c) {
		return
	}
	n, err := r.svc.CDNs.Delete(c.Request.Context(), []string{c.Param("id")})
	if err == nil && n > 0 {
		r.recordAudit(c, "cdn_rule_deleted", "cdn_rule", c.Param("id"), "")
	}
	response(c, gin.H{"deleted": n}, err, http.StatusOK)
}

func (r *Router) testCDNRule(c *gin.Context) {
	if !r.cdnReady(c) {
		return
	}
	var req struct {
		IPs    []string `json:"ips"`
		CNAMEs []string `json:"cnames"`
	}
	if !bind(c, &req) {
		return
	}
	provider, matched := r.svc.CDNs.Match(req.IPs, req.CNAMEs)
	c.JSON(http.StatusOK, gin.H{"matched": matched, "provider": provider})
}
