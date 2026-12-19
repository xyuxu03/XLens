package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/xyuxu/xlens/internal/service/contract"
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
	current, err := r.workerSettings.View(c.Request.Context())
	response(c, current, err, http.StatusOK)
}

// updateWorkerSettings handles PUT /settings/workers: either a built-in
// profile id (`{"profile":"light"}`) or a full capability plan
// (`{"capabilities":{...}}`). The plan form is validated before any resize,
// rolled back on failure, persisted only after every resize succeeded.
func (r *Router) updateWorkerSettings(c *gin.Context) {
	if !r.workersAdminReady(c) {
		return
	}
	var req struct {
		Capabilities map[string]int `json:"capabilities"`
		Profile      string         `json:"profile"`
	}
	if !bind(c, &req) {
		return
	}
	var (
		current platform.WorkerSettingsView
		err     error
	)
	if req.Profile != "" {
		if req.Capabilities != nil {
			response(c, nil, contract.Invalid("provide either profile or capabilities, not both"), http.StatusOK)
			return
		}
		current, err = r.workerSettings.ApplyProfile(c.Request.Context(), req.Profile)
	} else {
		_, err = r.workerSettings.Update(c.Request.Context(), platform.WorkerSettings{Capabilities: req.Capabilities})
		if err == nil {
			view, viewErr := r.workerSettings.View(c.Request.Context())
			if viewErr != nil {
				response(c, nil, viewErr, http.StatusOK)
				return
			}
			current = view
		}
	}
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "worker_settings_updated", "settings", "engine.workers", "")
	response(c, current, nil, http.StatusOK)
}
