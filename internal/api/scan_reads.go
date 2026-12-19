package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// scanEventsWindow serves GET /scans/:id/events/window: one bounded history
// window read newest-first from the database and returned oldest-to-newest.
// before/after are exclusive int64 seq cursors and are mutually exclusive.
func (r *Router) scanEventsWindow(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 300, 1, 1000)
	if !ok {
		return
	}
	before, hasBefore, ok := parseEventCursor(c, "before")
	if !ok {
		return
	}
	after, hasAfter, ok := parseEventCursor(c, "after")
	if !ok {
		return
	}
	if hasBefore && hasAfter {
		c.JSON(http.StatusBadRequest, gin.H{"error": "before and after are mutually exclusive"})
		return
	}
	window, err := r.svc.Scans.EventWindow(c.Request.Context(), c.Param("id"), before, after, limit)
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if secretHidden(c) {
		window = viewerEventWindow(window)
	}
	response(c, window, nil, http.StatusOK)
}

// parseEventCursor parses one decimal int64 event cursor. present reports
// whether the query parameter was supplied (an explicit 0 is still present so
// the transport can reject before+after together).
func parseEventCursor(c *gin.Context, name string) (value int64, present bool, ok bool) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return 0, false, true
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": name + " must be a non-negative int64 decimal"})
		return 0, false, false
	}
	return n, true, true
}

// scanObservations serves GET /scans/:id/observations: the independent
// observation timeline, ordered observed_at DESC, id DESC, separated from the
// asset results page. limit defaults to 200 and is capped at 1000.
func (r *Router) scanObservations(c *gin.Context) {
	limit, ok := boundedIntQuery(c, "limit", 200, 1, 1000)
	if !ok {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 1000000000)
	if !ok {
		return
	}
	withTotal := c.Query("with_total") == "1"
	list, err := r.svc.Scans.Observations(c.Request.Context(), c.Param("id"), c.Query("type"), limit, offset, withTotal)
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	if secretHidden(c) && list != nil {
		masked := *list
		masked.Items = model.MaskedObservations(list.Items)
		list = &masked
	}
	response(c, list, nil, http.StatusOK)
}
