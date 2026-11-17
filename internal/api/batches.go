package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/scan"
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
	if errors.Is(err, scan.ErrConfirmationRequired) {
		c.JSON(http.StatusAccepted, view)
		return
	}
	response(c, view, err, http.StatusCreated)
}

func (r *Router) listBatches(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	limit, ok := boundedIntQuery(c, "limit", 100, 1, 1000)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000000)
	if !ok {
		return
	}
	items, err := r.svc.Batches.List(c.Request.Context(), r.resolvePID(c), limit, offset)
	if err == nil && secretHidden(c) {
		items = viewerBatches(items)
	}
	response(c, gin.H{"items": items}, err, http.StatusOK)
}

func (r *Router) getBatch(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	view, err := r.svc.Batches.Get(c.Request.Context(), c.Param("id"))
	if err == nil && secretHidden(c) {
		view = viewerBatchView(view)
	}
	response(c, view, err, http.StatusOK)
}

func (r *Router) batchResults(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	res, err := r.svc.Batches.Results(c.Request.Context(), c.Param("id"))
	if err == nil && secretHidden(c) && res != nil {
		copy := *res
		copy.Scans = viewerScans(res.Scans)
		copy.Batch = viewerBatch(res.Batch)
		res = &copy
	}
	response(c, res, err, http.StatusOK)
}

func viewerBatchView(view *orchestration.BatchView) *orchestration.BatchView {
	if view == nil {
		return nil
	}
	copy := *view
	copy.Batch = viewerBatch(view.Batch)
	copy.Scans = viewerScans(view.Scans)
	if len(view.Estimates) > 0 {
		copy.Estimates = make(map[string]*scan.CreateScanResult, len(view.Estimates))
		for target, estimate := range view.Estimates {
			if estimate == nil {
				copy.Estimates[target] = nil
				continue
			}
			redacted := *estimate
			redacted.Scan = viewerScan(estimate.Scan)
			copy.Estimates[target] = &redacted
		}
	}
	return &copy
}

func viewerBatches(items []*model.Batch) []*model.Batch {
	out := make([]*model.Batch, 0, len(items))
	for _, item := range items {
		out = append(out, viewerBatch(item))
	}
	return out
}

func viewerBatch(item *model.Batch) *model.Batch {
	if item == nil {
		return nil
	}
	copy := *item
	copy.Params = redactRawJSON(item.Params)
	copy.Override = redactRawJSON(item.Override)
	return &copy
}

func (r *Router) stopBatch(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	view, err := r.svc.Batches.Stop(c.Request.Context(), c.Param("id"))
	response(c, view, err, http.StatusOK)
}
