package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/scan"
)

func (r *Router) createDiscovery(c *gin.Context) {
	var req scan.CreateScanRequest
	if !bind(c, &req) {
		return
	}
	if req.Strategy == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "strategy is required"})
		return
	}
	req.Pipeline = ""
	res, err := r.svc.Scans.Create(c.Request.Context(), req)
	if errors.Is(err, scan.ErrConfirmationRequired) {
		c.JSON(http.StatusAccepted, res)
		return
	}
	response(c, res, err, http.StatusCreated)
}

func (r *Router) listDiscoveries(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 100, 1, 500)
	if !ok {
		return
	}
	scans, err := r.svc.Scans.ListDiscoveries(c.Request.Context(), r.resolvePID(c), limit)
	if err == nil && secretHidden(c) {
		response(c, viewerScans(scans), nil, http.StatusOK)
		return
	}
	response(c, scans, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Scans
// ---------------------------------------------------------------------------
