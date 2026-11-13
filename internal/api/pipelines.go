package api

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/rules"
)

func (r *Router) listConverters(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"converters": rules.ListConverters()})
}

func (r *Router) pipelineStoreReady(c *gin.Context) bool {
	if r.svc.Pipelines == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "pipeline store not configured"})
		return false
	}
	return true
}

func (r *Router) listCustomPipelines(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	list, err := r.svc.Pipelines.List(c.Request.Context(), r.resolvePID(c))
	response(c, list, err, http.StatusOK)
}

func (r *Router) getCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	d, err := r.svc.Pipelines.Get(c.Request.Context(), c.Param("ref"))
	response(c, d, err, http.StatusOK)
}

func (r *Router) createCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	var req rules.PipelineRequest
	if !bind(c, &req) {
		return
	}
	d, err := r.svc.Pipelines.Create(c.Request.Context(), req)
	response(c, d, err, http.StatusCreated)
}

func (r *Router) updateCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	var req rules.PipelineRequest
	if !bind(c, &req) {
		return
	}
	d, err := r.svc.Pipelines.Update(c.Request.Context(), c.Param("ref"), req)
	response(c, d, err, http.StatusOK)
}

func (r *Router) deleteCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	err := r.svc.Pipelines.Delete(c.Request.Context(), c.Param("ref"))
	response(c, gin.H{"deleted": true}, err, http.StatusOK)
}

func (r *Router) validatePipeline(c *gin.Context) {
	if r.svc.Pipelines == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "pipeline store not configured"})
		return
	}
	var req rules.PipelineRequest
	if !bind(c, &req) {
		return
	}
	res, err := r.svc.Pipelines.ValidateSpec(req.Spec)
	if err != nil {
		mapError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (r *Router) importPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "read body: " + err.Error()})
		return
	}
	d, err := r.svc.Pipelines.ImportYAML(c.Request.Context(), body)
	response(c, d, err, http.StatusCreated)
}

func (r *Router) exportCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	b, err := r.svc.Pipelines.ExportYAML(c.Request.Context(), c.Param("ref"))
	if err != nil {
		mapError(c, err)
		return
	}
	c.Data(http.StatusOK, "application/yaml; charset=utf-8", b)
}

// ---------------------------------------------------------------------------
// Periodic schedules (M11)
// ---------------------------------------------------------------------------
