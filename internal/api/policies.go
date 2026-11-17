package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/rules"
)

func (r *Router) listPolicies(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"presets": rules.ListPolicies()})
}

// listPolicyPresets returns the built-in velocity presets with their real
// per-capability numbers, so the console can show why they differ.
func (r *Router) listPolicyPresets(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"presets": rules.ListPresetDetails()})
}

func (r *Router) policyStoreReady(c *gin.Context) bool {
	if r.svc.Policies == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "policy store not configured"})
		return false
	}
	return true
}

func (r *Router) listCustomPolicies(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	items, err := r.svc.Policies.List(c.Request.Context(), c.Query("project_id"))
	if err == nil && items == nil {
		items = []*model.PolicyDefinition{}
	}
	if err == nil && secretHidden(c) {
		response(c, viewerPolicies(items), nil, http.StatusOK)
		return
	}
	response(c, items, err, http.StatusOK)
}

func (r *Router) createCustomPolicy(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		rules.PolicyRequest
	}
	if !bind(c, &req) {
		return
	}
	item, err := r.svc.Policies.Create(c.Request.Context(), req.ProjectID, req.PolicyRequest)
	if err == nil {
		r.recordAudit(c, "policy_created", "scan_policy", item.ID, item.Name)
	}
	response(c, item, err, http.StatusCreated)
}

func (r *Router) getCustomPolicy(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	item, err := r.svc.Policies.Get(c.Request.Context(), c.Query("project_id"), c.Param("ref"))
	if err == nil && secretHidden(c) {
		response(c, viewerPolicy(item), nil, http.StatusOK)
		return
	}
	response(c, item, err, http.StatusOK)
}

func (r *Router) updateCustomPolicy(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		rules.PolicyRequest
	}
	if !bind(c, &req) {
		return
	}
	item, err := r.svc.Policies.Update(c.Request.Context(), req.ProjectID, c.Param("ref"), req.PolicyRequest)
	if err == nil {
		r.recordAudit(c, "policy_updated", "scan_policy", item.ID, item.Name)
	}
	response(c, item, err, http.StatusOK)
}

func (r *Router) deleteCustomPolicy(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	item, err := r.svc.Policies.Get(c.Request.Context(), c.Query("project_id"), c.Param("ref"))
	if err == nil {
		err = r.svc.Policies.Delete(c.Request.Context(), c.Query("project_id"), c.Param("ref"))
	}
	if err == nil {
		r.recordAudit(c, "policy_deleted", "scan_policy", item.ID, item.Name)
	}
	response(c, nil, err, http.StatusNoContent)
}

func (r *Router) listPipelines(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"pipelines": rules.ListPipelines()})
}

func (r *Router) listCapabilities(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"capabilities":                   rules.ListCapabilities(),
		"proxy_configured":               r.svc.ProxyConfigured(),
		"subfinder_providers_configured": r.svc.SubfinderConfigured,
		"vuln_configured":                r.svc.VulnConfigured,
		"vuln_template_dirs":             r.svc.VulnTemplateDirs,
	})
}

func (r *Router) listStrategies(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"strategies": rules.ListStrategies()})
}

// ---------------------------------------------------------------------------
// Custom pipelines (ADR 0010)
// ---------------------------------------------------------------------------
