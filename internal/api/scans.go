package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/scan"
)

func (r *Router) createScan(c *gin.Context) {
	var req scan.CreateScanRequest
	if !bind(c, &req) {
		return
	}
	res, err := r.svc.Scans.Create(c.Request.Context(), req)
	if errors.Is(err, scan.ErrConfirmationRequired) {
		c.JSON(http.StatusAccepted, res)
		return
	}
	response(c, res, err, http.StatusCreated)
}

// ---------------------------------------------------------------------------
// Batches (multi-target fan-out)
// ---------------------------------------------------------------------------

func (r *Router) estimateScan(c *gin.Context) {
	var req scan.CreateScanRequest
	if !bind(c, &req) {
		return
	}
	res, err := r.svc.Scans.Estimate(c.Request.Context(), req)
	response(c, res, err, http.StatusOK)
}

func (r *Router) listScans(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 100, 1, 1000)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000000)
	if !ok {
		return
	}
	q := model.ScanQuery{
		ProjectID: r.resolvePID(c),
		BatchID:   c.Query("batch_id"),
		Limit:     limit,
		Offset:    offset,
	}
	if st := c.Query("status"); st != "" {
		if !model.ScanStatus(st).Valid() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unknown scan status " + st})
			return
		}
		q.Statuses = []model.ScanStatus{model.ScanStatus(st)}
	}
	if s := strings.TrimSpace(c.Query("strategy")); s != "" {
		q.Pipelines = []string{s}
	}
	if s := strings.TrimSpace(c.Query("search")); s != "" {
		q.Search = s
	}
	if c.Query("with_total") == "1" {
		total, err := r.svc.Scans.Count(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		scans, err := r.svc.Scans.List(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		if scans == nil {
			scans = []*model.Scan{}
		}
		if secretHidden(c) {
			scans = viewerScans(scans)
		}
		c.JSON(http.StatusOK, gin.H{"items": scans, "total": total, "offset": q.Offset, "limit": q.Limit})
		return
	}
	scans, err := r.svc.Scans.List(c.Request.Context(), q)
	if err == nil && secretHidden(c) {
		response(c, viewerScans(scans), nil, http.StatusOK)
		return
	}
	response(c, scans, err, http.StatusOK)
}

func (r *Router) getScan(c *gin.Context) {
	sc, err := r.svc.Scans.Get(c.Request.Context(), c.Param("id"))
	if err == nil && secretHidden(c) {
		response(c, viewerScanDetail(sc), nil, http.StatusOK)
		return
	}
	response(c, sc, err, http.StatusOK)
}

func (r *Router) scanDiff(c *gin.Context) {
	diff, err := r.svc.Scans.Diff(c.Request.Context(), c.Param("id"))
	if err == nil && diff != nil && secretHidden(c) {
		nd := *diff
		nd.Assets = asset.MaskedAssets(nd.Assets)
		diff = &nd
	}
	response(c, diff, err, http.StatusOK)
}

func (r *Router) scanReport(c *gin.Context) {
	var opts []scan.ReportOption
	if secretHidden(c) {
		opts = append(opts, scan.WithSecretMasking())
	}
	rep, err := r.svc.Scans.Report(c.Request.Context(), c.Param("id"), c.Query("format"), opts...)
	if err != nil {
		mapError(c, err)
		return
	}
	if secretHidden(c) && rep.Format == scan.ReportFormatJSON {
		rep.Body = redactRawJSON(rep.Body)
	}
	c.Header("Content-Disposition", `attachment; filename="`+rep.Filename+`"`)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, rep.MIME, rep.Body)
}

func (r *Router) scanSummary(c *gin.Context) {
	sum, err := r.svc.Scans.Summary(c.Request.Context(), c.Param("id"))
	response(c, sum, err, http.StatusOK)
}

func (r *Router) scanTargets(c *gin.Context) {
	from, ok := boundedIntQuery(c, "from", 0, 0, 1000000000)
	if !ok {
		return
	}
	limit, ok := boundedIntQuery(c, "limit", 200, 1, 1000)
	if !ok {
		return
	}
	tv, err := r.svc.Scans.Targets(c.Request.Context(), c.Param("id"), from, limit)
	response(c, tv, err, http.StatusOK)
}

func (r *Router) batchScans(c *gin.Context) {
	var req struct {
		Action string   `json:"action"`
		IDs    []string `json:"ids"`
		Mode   string   `json:"mode"`
	}
	if !bind(c, &req) {
		return
	}
	res, err := r.svc.Scans.Batch(c.Request.Context(), req.Action, req.IDs, req.Mode)
	response(c, res, err, http.StatusOK)
}

func (r *Router) pauseScan(c *gin.Context) {
	var req struct {
		Mode string `json:"mode"`
	}
	if !bind(c, &req) {
		return
	}
	if req.Mode == "" {
		req.Mode = "drain"
	}
	response(c, gin.H{"status": "pausing"}, r.svc.Scans.Pause(c.Request.Context(), c.Param("id"), req.Mode), http.StatusAccepted)
}

func (r *Router) resumeScan(c *gin.Context) {
	response(c, gin.H{"status": "resumed"}, r.svc.Scans.Resume(c.Request.Context(), c.Param("id")), http.StatusAccepted)
}

func (r *Router) cancelScan(c *gin.Context) {
	response(c, gin.H{"status": "cancelled"}, r.svc.Scans.Cancel(c.Request.Context(), c.Param("id")), http.StatusAccepted)
}

func (r *Router) retryScan(c *gin.Context) {
	response(c, gin.H{"status": "retrying"}, r.svc.Scans.Retry(c.Request.Context(), c.Param("id")), http.StatusAccepted)
}

func (r *Router) restartScan(c *gin.Context) {
	res, err := r.svc.Scans.Restart(c.Request.Context(), c.Param("id"))
	response(c, res, err, http.StatusCreated)
}

func (r *Router) deleteScan(c *gin.Context) {
	if err := r.svc.Scans.Delete(c.Request.Context(), c.Param("id")); err != nil {
		mapError(c, err)
		return
	}
	c.JSON(http.StatusNoContent, nil)
}

func (r *Router) appendStage(c *gin.Context) {
	var st model.Stage
	if !bind(c, &st) {
		return
	}
	response(c, gin.H{"status": "appended"}, r.svc.Scans.AppendStage(c.Request.Context(), c.Param("id"), &st), http.StatusCreated)
}

func (r *Router) scanResults(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 500, 1, 1000)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000000)
	if !ok {
		return
	}
	res, err := r.svc.Scans.Results(c.Request.Context(), c.Param("id"),
		c.Query("type"), limit, offset, c.Query("with_total") == "1")
	if err == nil && res != nil && secretHidden(c) {
		nr := *res
		nr.Assets = asset.MaskedAssets(nr.Assets)
		nr.Observations = model.MaskedObservations(nr.Observations)
		res = &nr
	}
	response(c, res, err, http.StatusOK)
}

func (r *Router) scanEvents(c *gin.Context) {
	since, ok := nonNegativeInt64Query(c, "since", 0)
	if !ok {
		return
	}
	limit, ok := boundedIntQuery(c, "limit", 200, 1, 1000)
	if !ok {
		return
	}
	events, err := r.svc.Scans.Events(c.Request.Context(), c.Param("id"), since, limit)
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

// ---------------------------------------------------------------------------
// Assets / endpoints
// ---------------------------------------------------------------------------
