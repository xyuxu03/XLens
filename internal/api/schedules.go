package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/orchestration"
)

func (r *Router) scheduleStoreReady(c *gin.Context) bool {
	if r.svc.Schedules == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "schedule store not configured"})
		return false
	}
	return true
}

func (r *Router) listSchedules(c *gin.Context) {
	if !r.scheduleStoreReady(c) {
		return
	}
	list, err := r.svc.Schedules.List(c.Request.Context(), r.resolvePID(c))
	response(c, list, err, http.StatusOK)
}

func (r *Router) getSchedule(c *gin.Context) {
	if !r.scheduleStoreReady(c) {
		return
	}
	sc, err := r.svc.Schedules.Get(c.Request.Context(), c.Param("ref"))
	response(c, sc, err, http.StatusOK)
}

func (r *Router) scheduleChanges(c *gin.Context) {
	if r.svc.Monitor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "monitor support is not configured"})
		return
	}
	changes, err := r.svc.Monitor.Changes(c.Request.Context(), c.Param("ref"))
	response(c, gin.H{"items": changes}, err, http.StatusOK)
}

func (r *Router) createSchedule(c *gin.Context) {
	if !r.scheduleStoreReady(c) {
		return
	}
	var req orchestration.CreateScheduleRequest
	if !bind(c, &req) {
		return
	}
	sc, err := r.svc.Schedules.Create(c.Request.Context(), req)
	response(c, sc, err, http.StatusCreated)
}

func (r *Router) updateSchedule(c *gin.Context) {
	if !r.scheduleStoreReady(c) {
		return
	}
	var req orchestration.CreateScheduleRequest
	if !bind(c, &req) {
		return
	}
	sc, err := r.svc.Schedules.Update(c.Request.Context(), c.Param("ref"), req)
	response(c, sc, err, http.StatusOK)
}

func (r *Router) deleteSchedule(c *gin.Context) {
	if !r.scheduleStoreReady(c) {
		return
	}
	err := r.svc.Schedules.Delete(c.Request.Context(), c.Param("ref"))
	response(c, gin.H{"deleted": true}, err, http.StatusOK)
}

func (r *Router) enableSchedule(c *gin.Context) {
	r.setScheduleEnabled(c, true)
}

func (r *Router) disableSchedule(c *gin.Context) {
	r.setScheduleEnabled(c, false)
}

func (r *Router) setScheduleEnabled(c *gin.Context, enabled bool) {
	if !r.scheduleStoreReady(c) {
		return
	}
	sc, err := r.svc.Schedules.SetEnabled(c.Request.Context(), c.Param("ref"), enabled)
	response(c, sc, err, http.StatusOK)
}

func (r *Router) runSchedule(c *gin.Context) {
	if !r.scheduleStoreReady(c) {
		return
	}
	sc, err := r.svc.Schedules.RunNow(c.Request.Context(), c.Param("ref"))
	response(c, sc, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Notification channels (M11)
// ---------------------------------------------------------------------------
