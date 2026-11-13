package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/orchestration"
)

func (r *Router) createBatch(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	var req orchestration.CreateBatchRequest
	if !bind(c, &req) {
		return
	}
	if req.ProjectID == "" {
		req.ProjectID = r.resolvePID(c)
	}
	view, err := r.svc.Batches.Create(c.Request.Context(), req)
	response(c, view, err, http.StatusCreated)
}

func (r *Router) listBatches(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	items, err := r.svc.Batches.List(c.Request.Context(), r.resolvePID(c), intQuery(c, "limit", 100), intQuery(c, "offset", 0))
	response(c, gin.H{"items": items}, err, http.StatusOK)
}

func (r *Router) getBatch(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	view, err := r.svc.Batches.Get(c.Request.Context(), c.Param("id"))
	response(c, view, err, http.StatusOK)
}

func (r *Router) batchResults(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	res, err := r.svc.Batches.Results(c.Request.Context(), c.Param("id"))
	response(c, res, err, http.StatusOK)
}

func (r *Router) stopBatch(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	view, err := r.svc.Batches.Stop(c.Request.Context(), c.Param("id"))
	response(c, view, err, http.StatusOK)
}
