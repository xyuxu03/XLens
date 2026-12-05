package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/pagewatch"
)

// ---------------------------------------------------------------------------
// Page / JS watches (/page-watches)
//
// CRUD plus the observation history surface of pagewatch.Service. Two access
// tiers by design:
//
//   - metadata (watch rows, observation rows), readable by every
//     authenticated principal including viewers;
//   - raw material (observation bodies, the latest body, diffs) readable by
//     admin/system_admin only — page bodies routinely carry credentials,
//     sessions or PII, so a viewer must never obtain them.
//
// There is deliberately no "fetch now" endpoint: fetching happens through the
// fixed pipeline (executor + scan machinery) so this feature never becomes
// a second scanning chain.
// ---------------------------------------------------------------------------

// pageWatchReady answers the optional-service gate.
func (r *Router) pageWatchReady(c *gin.Context) bool {
	if r.svc.PageWatch == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "page watch store not configured"})
		return false
	}
	return true
}

// watchableBodyVisible enforces the raw-material tier: any authenticated
// non-viewer principal, plus local/permissive runs (no principal configured).
func watchableBodyVisible(c *gin.Context) bool {
	if p := principalOf(c); p != nil && !p.Admin() {
		c.JSON(http.StatusForbidden, gin.H{"error": "viewer role cannot access watch bodies or diffs"})
		return false
	}
	return true
}

// mapWatchError projects the service sentinels onto the transport error
// conventions; request-shape failures arrive as ErrInvalidWatch (422) and
// row misses as the shared not-found (404).
func mapWatchError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pagewatch.ErrWatchNotFound):
		return contract.NotFound("page watch not found")
	case errors.Is(err, pagewatch.ErrObservationNotFound):
		return contract.NotFound("page observation not found")
	case errors.Is(err, pagewatch.ErrContentNotFound):
		return contract.NotFound("watch content not found yet")
	case errors.Is(err, pagewatch.ErrContentNotText):
		return contract.Invalid("content is not valid UTF-8 text; use ?download=1 for raw bytes")
	case errors.Is(err, pagewatch.ErrWatchExists):
		return contract.Conflict("page watch already exists")
	case errors.Is(err, pagewatch.ErrInvalidWatch):
		return contract.Invalid(err.Error())
	default:
		return err
	}
}

// resolveWatchProject resolves the public project addressing form; empty is
// invalid for every watch call (watches are always project-owned).
func (r *Router) resolveWatchProject(c *gin.Context, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", contract.Invalid("project_id is required")
	}
	if p, err := r.svc.Projects.ResolveID(c.Request.Context(), raw); err == nil && p != "" {
		return p, nil
	}
	return raw, nil
}

// listPageWatches handles GET /page-watches?project_id&limit&offset
// (+with_total=1 for the paged envelope).
func (r *Router) listPageWatches(c *gin.Context) {
	if !r.pageWatchReady(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	limit, ok := boundedIntQuery(c, "limit", 100, 1, 500)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000)
	if !ok {
		return
	}
	list, err := r.svc.PageWatch.ListWatches(c.Request.Context(), projectID, limit, offset)
	if err != nil {
		response(c, nil, mapWatchError(err), http.StatusOK)
		return
	}
	if c.Query("with_total") == "1" {
		total, terr := r.svc.PageWatch.CountWatches(c.Request.Context(), projectID)
		if terr != nil {
			response(c, nil, mapWatchError(terr), http.StatusOK)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": list, "total": total, "offset": offset, "limit": limit})
		return
	}
	response(c, list, nil, http.StatusOK)
}

// createPageWatch handles POST /page-watches: {project_id, url, kind
// (page|js), enabled, interval_seconds, cron}. interval_seconds is the
// transport spelling of the duration field (a whole number of seconds).
func (r *Router) createPageWatch(c *gin.Context) {
	if !r.pageWatchReady(c) {
		return
	}
	var req struct {
		ProjectID      string `json:"project_id"`
		URL            string `json:"url"`
		Kind           string `json:"kind"`
		Enabled        bool   `json:"enabled"`
		IntervalSecond *int64 `json:"interval_seconds"`
		Cron           string `json:"cron"`
	}
	if !bind(c, &req) {
		return
	}
	interval := time.Duration(0)
	if req.IntervalSecond != nil {
		interval = time.Duration(*req.IntervalSecond) * time.Second
	}
	watch, err := r.svc.PageWatch.CreateWatch(c.Request.Context(), pagewatch.CreateWatchRequest{
		ProjectID: req.ProjectID, URL: req.URL, Kind: pagewatch.Kind(req.Kind),
		Enabled: req.Enabled, Interval: interval, Cron: req.Cron,
	})
	response(c, watch, mapWatchError(err), http.StatusCreated)
}

// getPageWatch handles GET /page-watches/:id?project_id= — metadata only.
func (r *Router) getPageWatch(c *gin.Context) {
	if !r.pageWatchReady(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	watch, err := r.svc.PageWatch.GetWatch(c.Request.Context(), projectID, c.Param("id"))
	response(c, watch, mapWatchError(err), http.StatusOK)
}

// updatePageWatch handles PUT /page-watches/:id — a partial update keyed on
// ?project_id= (or body project_id); interval_seconds and cron mutually
// exclusive, validated by the service.
func (r *Router) updatePageWatch(c *gin.Context) {
	if !r.pageWatchReady(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, firstNonEmpty(c.Query("project_id"), ""))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	var req struct {
		ProjectID      string  `json:"project_id"`
		URL            *string `json:"url"`
		Kind           *string `json:"kind"`
		Enabled        *bool   `json:"enabled"`
		IntervalSecond *int64  `json:"interval_seconds"`
		Cron           *string `json:"cron"`
	}
	if !bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.ProjectID) != "" {
		if resolved, rerr := r.resolveWatchProject(c, req.ProjectID); rerr == nil && resolved != "" && resolved != projectID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "project_id does not match the watch owner"})
			return
		}
	}
	update := pagewatch.UpdateWatchRequest{URL: req.URL, Enabled: req.Enabled, Cron: req.Cron}
	if req.Kind != nil {
		kind := pagewatch.Kind(*req.Kind)
		update.Kind = &kind
	}
	if req.IntervalSecond != nil {
		interval := time.Duration(*req.IntervalSecond) * time.Second
		update.Interval = &interval
	}
	watch, err := r.svc.PageWatch.UpdateWatch(c.Request.Context(), projectID, c.Param("id"), update)
	response(c, watch, mapWatchError(err), http.StatusOK)
}

// deletePageWatch handles DELETE /page-watches/:id?project_id=.
func (r *Router) deletePageWatch(c *gin.Context) {
	if !r.pageWatchReady(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if derr := r.svc.PageWatch.DeleteWatch(c.Request.Context(), projectID, c.Param("id")); derr != nil {
		response(c, gin.H{"deleted": true}, mapWatchError(derr), http.StatusOK)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

// enablePageWatch / disablePageWatch toggle the watch scheduler flag.
func (r *Router) enablePageWatch(c *gin.Context) { r.setPageWatchEnabled(c, true) }

func (r *Router) disablePageWatch(c *gin.Context) { r.setPageWatchEnabled(c, false) }

func (r *Router) setPageWatchEnabled(c *gin.Context, enabled bool) {
	if !r.pageWatchReady(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	update := pagewatch.UpdateWatchRequest{Enabled: &enabled}
	watch, uerr := r.svc.PageWatch.UpdateWatch(c.Request.Context(), projectID, c.Param("id"), update)
	response(c, watch, mapWatchError(uerr), http.StatusOK)
}

// listWatchObservations handles GET /page-watches/:id/observations — the
// metadata-only history (status, hash, length, similarity, change kind).
func (r *Router) listWatchObservations(c *gin.Context) {
	if !r.pageWatchReady(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	limit, ok := boundedIntQuery(c, "limit", 50, 1, 500)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000)
	if !ok {
		return
	}
	list, err := r.svc.PageWatch.ListObservations(c.Request.Context(), projectID, c.Param("id"), limit, offset)
	if err != nil {
		response(c, nil, mapWatchError(err), http.StatusOK)
		return
	}
	if c.Query("with_total") == "1" {
		total, terr := r.svc.PageWatch.CountObservations(c.Request.Context(), projectID, c.Param("id"))
		if terr != nil {
			response(c, nil, mapWatchError(terr), http.StatusOK)
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": list, "total": total, "offset": offset, "limit": limit})
		return
	}
	response(c, list, nil, http.StatusOK)
}

// getWatchLatestContent handles GET /page-watches/:id/observations/latest/
// content — the newest fetched body (admin/system_admin only).
func (r *Router) getWatchLatestContent(c *gin.Context) {
	if !r.pageWatchReady(c) {
		return
	}
	if !watchableBodyVisible(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	hash, body, contentType, ok, err := r.svc.PageWatch.GetLatestContent(c.Request.Context(), projectID, c.Param("id"))
	if err != nil {
		response(c, nil, mapWatchError(err), http.StatusOK)
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "watch content not found yet"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"body_hash": hash, "body": body, "content_type": contentType})
}

// getWatchObservationContent handles GET /page-watches/:id/observations/:obs/
// content (admin/system_admin only).
func (r *Router) getWatchObservationContent(c *gin.Context) {
	if !r.pageWatchReady(c) {
		return
	}
	if !watchableBodyVisible(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	obsID, err := strconv.ParseInt(c.Param("obs"), 10, 64)
	if err != nil || obsID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "observation id must be a positive integer"})
		return
	}
	content, err := r.svc.PageWatch.GetObservationContent(c.Request.Context(), projectID, obsID)
	if err != nil {
		response(c, nil, mapWatchError(err), http.StatusOK)
		return
	}
	if content.Observation.WatchID != c.Param("id") {
		c.JSON(http.StatusNotFound, gin.H{"error": "page observation not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"observation":  content.Observation,
		"body":         content.Body,
		"content_type": content.ContentType,
	})
}

// watchDiff handles GET /page-watches/:id/diff?from=&to=&lines= — bounded
// line diff between two observations (admin/system_admin only). Defaults
// select the two most recent observations by forward-id pagination.
func (r *Router) watchDiff(c *gin.Context) {
	if !r.pageWatchReady(c) {
		return
	}
	if !watchableBodyVisible(c) {
		return
	}
	projectID, err := r.resolveWatchProject(c, c.Query("project_id"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	watchID := c.Param("id")
	fromID, toID := int64(0), int64(0)
	if raw := c.Query("from"); raw != "" {
		if fromID, err = strconv.ParseInt(raw, 10, 64); err != nil || fromID <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "from must be a positive observation id"})
			return
		}
	}
	if raw := c.Query("to"); raw != "" {
		if toID, err = strconv.ParseInt(raw, 10, 64); err != nil || toID <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "to must be a positive observation id"})
			return
		}
	}
	lines, ok := boundedIntQuery(c, "lines", 200, 1, 10000)
	if !ok {
		return
	}
	if fromID == 0 || toID == 0 {
		obs, oerr := r.svc.PageWatch.ListObservations(c.Request.Context(), projectID, watchID, 2, 0)
		if oerr != nil {
			response(c, nil, mapWatchError(oerr), http.StatusOK)
			return
		}
		if len(obs) < 2 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "at least two observations are required for a diff; pass from/to explicitly otherwise"})
			return
		}
		// Newest first per the history query order.
		if fromID == 0 {
			fromID = obs[1].ID
		}
		if toID == 0 {
			toID = obs[0].ID
		}
	}
	diff, derr := r.svc.PageWatch.Diff(c.Request.Context(), projectID, watchID, fromID, toID, lines)
	response(c, diff, mapWatchError(derr), http.StatusOK)
}
