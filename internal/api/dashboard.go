package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func (r *Router) dashboardOverview(c *gin.Context) {
	if r.svc.Dashboard == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "dashboard store not configured"})
		return
	}
	projectID := c.Query("project_id")
	if projectID != "" {
		resolved, err := r.svc.Projects.ResolveID(c.Request.Context(), projectID)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		projectID = resolved
	}
	overview, err := r.svc.Dashboard.Overview(c.Request.Context(), projectID, intQuery(c, "days", 7))
	response(c, overview, err, http.StatusOK)
}

func (r *Router) listGlobalEvents(c *gin.Context) {
	if r.svc.Dashboard == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "event store not configured"})
		return
	}
	before := int64Query(c, "before_seq", 0)
	since := int64Query(c, "since_seq", 0)
	if before > 0 && since > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "before_seq and since_seq are mutually exclusive"})
		return
	}
	var (
		events []*model.ScanEvent
		err    error
	)
	if since > 0 {
		events, err = r.svc.Dashboard.LatestEvents(c.Request.Context(), since, intQuery(c, "limit", 20), c.Query("type"))
	} else {
		events, err = r.svc.Dashboard.RecentEvents(c.Request.Context(), before, intQuery(c, "limit", 20), c.Query("type"))
	}
	if err == nil && secretHidden(c) {
		for _, event := range events {
			if event.Type == "asset_discovered" && event.Payload["asset_type"] == string(asset.TypeSecret) {
				value, _ := event.Payload["value"].(string)
				event.Payload["value"] = asset.MaskSecretValue(value)
			}
		}
	}
	response(c, events, err, http.StatusOK)
}
