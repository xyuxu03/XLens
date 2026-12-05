package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/platform"
)

// ---------------------------------------------------------------------------
// Worker slot hot-resize (/settings/workers, system_admin only)
//
// The worker plane's per-capability slot counts live in the process pool; this
// surface only reports and reshapes them. It never touches scan policy, QPS
// or PPS — those stay in /settings/scan.
// ---------------------------------------------------------------------------

// workersAdminReady gates the system_admin-only settings/workers surface.
// Viewer/admin get 403 (not 501): the privilege is fixed, the availability
// is not — a 501 here would leak capability info to non-admins.
func (r *Router) workersAdminReady(c *gin.Context) bool {
	if r.workerSettings == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "worker settings not configured"})
		return false
	}
	return true
}

// getWorkerSettings handles GET /settings/workers: the current effective slot
// plan — the live worker targets for every registered capability.
func (r *Router) getWorkerSettings(c *gin.Context) {
	if !r.workersAdminReady(c) {
		return
	}
	current, err := r.workerSettings.Current(c.Request.Context())
	response(c, current, err, http.StatusOK)
}

// updateWorkerSettings handles PUT /settings/workers: a full plan replacement
// validated before any resize, rolled back on failure, persisted only after
// every resize succeeded.
func (r *Router) updateWorkerSettings(c *gin.Context) {
	if !r.workersAdminReady(c) {
		return
	}
	var req platform.WorkerSettings
	if !bind(c, &req) {
		return
	}
	current, err := r.workerSettings.Update(c.Request.Context(), req)
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "worker_settings_updated", "settings", "engine.workers", "")
	response(c, current, nil, http.StatusOK)
}
