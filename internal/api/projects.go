package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/project"
)

func (r *Router) createProject(c *gin.Context) {
	var req project.CreateProjectRequest
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.Create(c.Request.Context(), req)
	response(c, p, err, http.StatusCreated)
}

func (r *Router) listProjects(c *gin.Context) {
	ps, err := r.svc.Projects.List(c.Request.Context())
	if err == nil && secretHidden(c) {
		response(c, viewerProjects(ps), nil, http.StatusOK)
		return
	}
	response(c, ps, err, http.StatusOK)
}

// projectScanCounts returns one grouped scan total per project so the project
// management page no longer issues one list request per project.
func (r *Router) projectScanCounts(c *gin.Context) {
	if r.svc.Scans == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "scan store not configured"})
		return
	}
	counts, err := r.svc.Scans.CountsByProject(c.Request.Context())
	response(c, counts, err, http.StatusOK)
}

func (r *Router) getProject(c *gin.Context) {
	p, err := r.svc.Projects.Get(c.Request.Context(), c.Param("id"))
	if err == nil && secretHidden(c) {
		response(c, viewerProject(p), nil, http.StatusOK)
		return
	}
	response(c, p, err, http.StatusOK)
}

func (r *Router) deleteProject(c *gin.Context) {
	if err := r.svc.Projects.Delete(c.Request.Context(), c.Param("id")); err != nil {
		mapError(c, err)
		return
	}
	c.JSON(http.StatusNoContent, nil)
}

func (r *Router) updateProjectScope(c *gin.Context) {
	var req struct {
		ScopeDomains []string `json:"scope_domains"`
		ScopeCIDRs   []string `json:"scope_cidrs"`
	}
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.UpdateScope(c.Request.Context(), c.Param("id"), req.ScopeDomains, req.ScopeCIDRs)
	response(c, p, err, http.StatusOK)
}

func (r *Router) updateProjectGroup(c *gin.Context) {
	var req struct {
		Group string `json:"group"`
	}
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.UpdateGroup(c.Request.Context(), c.Param("id"), req.Group)
	response(c, p, err, http.StatusOK)
}

func (r *Router) updateProjectEgress(c *gin.Context) {
	var req struct {
		EgressPolicy map[string]any `json:"egress_policy"`
	}
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.UpdateEgress(c.Request.Context(), c.Param("id"), req.EgressPolicy)
	response(c, p, err, http.StatusOK)
}

func (r *Router) updateProjectAuth(c *gin.Context) {
	var req struct {
		Auth map[string]any `json:"auth"`
	}
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.UpdateAuth(c.Request.Context(), c.Param("id"), req.Auth)
	response(c, p, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Targets
// ---------------------------------------------------------------------------

func (r *Router) parseTargets(c *gin.Context) {
	var req struct {
		Targets []string `json:"targets"`
	}
	if !bind(c, &req) {
		return
	}
	c.JSON(http.StatusOK, r.svc.Scans.ParseTargets(req.Targets))
}

// ---------------------------------------------------------------------------
// Meta
// ---------------------------------------------------------------------------
