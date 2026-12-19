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
	withTotal := c.Query("with_total") == "1"
	// view=compact is the lightweight list projection (target_count + a
	// three-value preview, no policy snapshot). The default keeps the legacy
	// structure unchanged.
	if c.Query("view") == "compact" {
		r.listScansCompact(c, q, withTotal)
		return
	}
	if withTotal {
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

// listScansCompact serves GET /scans?view=compact. The response is an object
// (items/offset/limit, plus total when with_total=1) because the compact view
// is new; callers opt into it explicitly. allowed_actions is derived from the
// caller's role and the current status (a UI hint; the write path re-checks).
func (r *Router) listScansCompact(c *gin.Context, q model.ScanQuery, withTotal bool) {
	ctx := c.Request.Context()
	var total int
	if withTotal {
		n, err := r.svc.Scans.Count(ctx, q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		total = n
	}
	items, err := r.svc.Scans.ListCompact(ctx, q)
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if items == nil {
		items = []*scan.ScanCompactItem{}
	}
	viewer := secretHidden(c)
	for _, item := range items {
		item.AllowedActions = scan.AllowedScanActions(item.Status, viewer)
	}
	body := gin.H{"items": items, "offset": q.Offset, "limit": q.Limit}
	if withTotal {
		body["total"] = total
	}
	c.JSON(http.StatusOK, body)
}

// scanStatusCounts returns one grouped status tally for the scan list,
// replacing the five per-status `limit=1&with_total=1` list requests.
func (r *Router) scanStatusCounts(c *gin.Context) {
	if r.svc.Scans == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "scan store not configured"})
		return
	}
	counts, err := r.svc.Scans.StatusCounts(c.Request.Context(), r.resolvePID(c))
	response(c, counts, err, http.StatusOK)
}

func (r *Router) getScan(c *gin.Context) {
	// view=summary is the lightweight detail header + stage summary + target
	// total/preview (no full target list, no policy snapshot). The default
	// keeps the legacy detail contract unchanged.
	if c.Query("view") == "summary" {
		sum, err := r.svc.Scans.GetSummary(c.Request.Context(), c.Param("id"))
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		viewer := secretHidden(c)
		if viewer {
			sum = viewerScanDetailSummary(sum)
		}
		if sum != nil && sum.Scan != nil {
			sum.AllowedActions = scan.AllowedScanActions(sum.Scan.Status, viewer)
		}
		response(c, sum, nil, http.StatusOK)
		return
	}
	sc, err := r.svc.Scans.Get(c.Request.Context(), c.Param("id"))
	if err == nil && secretHidden(c) {
		response(c, viewerScanDetail(sc), nil, http.StatusOK)
		return
	}
	response(c, sc, err, http.StatusOK)
}

func (r *Router) scanDiff(c *gin.Context) {
	// view=paged splits aggregate counts (by_type, total) from the paged
	// detail rows. The default keeps the legacy diff fields untouched.
	if c.Query("view") == "paged" {
		limit, ok := boundedIntQuery(c, "limit", 100, 1, 1000)
		if !ok {
			return
		}
		offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000000)
		if !ok {
			return
		}
		page, err := r.svc.Scans.DiffPage(c.Request.Context(), c.Param("id"), c.Query("type"), limit, offset)
		if err == nil && page != nil && secretHidden(c) {
			np := *page
			np.Assets = asset.MaskedAssets(np.Assets)
			page = &np
		}
		response(c, page, err, http.StatusOK)
		return
	}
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

func (r *Router) scanResults(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 500, 1, 1000)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000000)
	if !ok {
		return
	}
	// include_observations defaults to true (legacy behaviour); the asset tab
	// passes 0 so it does not fetch the independent observation timeline.
	includeObservations := true
	if parsed, valid := parseBoolQuery(c.Query("include_observations")); valid {
		includeObservations = parsed
	}
	res, err := r.svc.Scans.Results(c.Request.Context(), c.Param("id"),
		c.Query("type"), limit, offset, c.Query("with_total") == "1", includeObservations)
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
