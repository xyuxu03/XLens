package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	xlai "github.com/xyuxu/xlens/internal/ai"
)

func (r *Router) aiAvailable(c *gin.Context) bool {
	if r.ai == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "ai service not configured"})
		return false
	}
	return true
}

func (r *Router) getAIConfig(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	cfg, err := r.ai.Config(c.Request.Context())
	respondAI(c, cfg, err, http.StatusOK)
}

func (r *Router) updateAIConfig(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	var cfg xlai.Config
	if !bind(c, &cfg) {
		return
	}
	out, err := r.ai.UpdateConfig(c.Request.Context(), cfg)
	if err == nil {
		r.recordAudit(c, "ai_config_updated", "settings", "ai.runtime", "")
	}
	respondAI(c, out, err, http.StatusOK)
}

func (r *Router) testAIConfig(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	result, err := r.ai.TestModel(c.Request.Context())
	if err == nil {
		r.recordAudit(c, "ai_config_tested", "settings", "ai.runtime", "")
	}
	respondAI(c, result, err, http.StatusOK)
}

func (r *Router) createAIRun(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	var req struct {
		AssetID string `json:"asset_id"`
	}
	if !bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.AssetID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "asset_id is required"})
		return
	}
	result, err := r.ai.AnalyzeAsset(c.Request.Context(), req.AssetID)
	if err == nil {
		r.recordAudit(c, "ai_service_insight_created", "ai_run", result.Run.ID, "asset="+result.Run.AssetID)
	}
	respondAI(c, result, err, http.StatusOK)
}

func (r *Router) createAIAssistRun(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	var req struct {
		AssetID string `json:"asset_id"`
	}
	if !bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.AssetID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "asset_id is required"})
		return
	}
	result, err := r.ai.StartAssist(c.Request.Context(), req.AssetID)
	if err == nil {
		r.recordAudit(c, "ai_assist_started", "ai_run", result.Run.ID, "asset="+result.Run.AssetID)
	}
	respondAI(c, result, err, http.StatusOK)
}

// createAIJSAnalyze runs AI JS -> API extraction over caller-supplied JS
// sources and (when the sink is wired) writes the validated endpoint
// candidates as assets with source "ai".
func (r *Router) createAIJSAnalyze(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	var req xlai.JSAPIAnalyzeRequest
	if !bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "project_id is required"})
		return
	}
	result, err := r.ai.AnalyzeJSEndpoints(c.Request.Context(), req)
	if err == nil {
		r.recordAudit(c, "ai_js_analyze_created", "ai_run", result.Run.ID, "project="+req.ProjectID)
	}
	respondAI(c, result, err, http.StatusOK)
}

func (r *Router) cancelAIRun(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	run, err := r.ai.CancelRun(c.Request.Context(), c.Param("id"))
	if err == nil {
		r.recordAudit(c, "ai_run_cancelled", "ai_run", run.ID, "")
	}
	respondAI(c, run, err, http.StatusOK)
}

func (r *Router) getAIAction(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	action, err := r.ai.GetAction(c.Request.Context(), c.Param("id"))
	respondAI(c, action, err, http.StatusOK)
}

func (r *Router) listAIActions(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	actions, err := r.ai.ListActions(c.Request.Context(), xlai.ActionQuery{
		RunID: c.Query("run_id"), ProjectID: c.Query("project_id"), Status: xlai.ActionStatus(c.Query("status")),
		Limit: intQuery(c, "limit", 20), Offset: intQuery(c, "offset", 0),
	})
	respondAI(c, actions, err, http.StatusOK)
}

func (r *Router) decideAIAction(c *gin.Context, approved bool) {
	if !r.aiAvailable(c) {
		return
	}
	result, err := r.ai.DecideAction(c.Request.Context(), c.Param("id"), approved)
	if err == nil {
		decision := "rejected"
		if approved {
			decision = "approved"
		}
		r.recordAudit(c, "ai_action_"+decision, "ai_action", c.Param("id"), "run="+result.Run.ID)
	}
	respondAI(c, result, err, http.StatusOK)
}

func (r *Router) approveAIAction(c *gin.Context) { r.decideAIAction(c, true) }
func (r *Router) rejectAIAction(c *gin.Context)  { r.decideAIAction(c, false) }

func (r *Router) stopAIAction(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	action, err := r.ai.StopAction(c.Request.Context(), c.Param("id"))
	if err == nil {
		r.recordAudit(c, "ai_action_stopped", "ai_action", action.ID, "scan="+action.ReconRunID)
	}
	respondAI(c, action, err, http.StatusOK)
}

func (r *Router) getAIRun(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	run, err := r.ai.GetRun(c.Request.Context(), c.Param("id"))
	respondAI(c, run, err, http.StatusOK)
}

func (r *Router) listAIRuns(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	runs, err := r.ai.ListRuns(c.Request.Context(), xlai.RunQuery{
		ProjectID: c.Query("project_id"), AssetID: c.Query("asset_id"),
		Limit: intQuery(c, "limit", 20), Offset: intQuery(c, "offset", 0),
	})
	respondAI(c, runs, err, http.StatusOK)
}

func (r *Router) getAIInsight(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	insight, err := r.ai.GetInsight(c.Request.Context(), c.Param("id"))
	respondAI(c, insight, err, http.StatusOK)
}

func (r *Router) listAIInsights(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	insights, err := r.ai.ListInsights(c.Request.Context(), xlai.InsightQuery{
		ProjectID: c.Query("project_id"), AssetID: c.Query("asset_id"),
		Limit: intQuery(c, "limit", 20), Offset: intQuery(c, "offset", 0),
	})
	respondAI(c, insights, err, http.StatusOK)
}

// createAIChat runs the conversational intent router: the model turns a
// natural-language goal into a small number of platform tool calls
// (recon_start / search_assets / get_asset_overview / recon_status).
func (r *Router) createAIChat(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	var req xlai.ChatRequest
	if !bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "project_id is required"})
		return
	}
	result, err := r.ai.Chat(c.Request.Context(), req)
	if err == nil {
		r.recordAudit(c, "ai_chat_run", "ai_run", result.Run.ID, "project="+req.ProjectID)
	}
	respondAI(c, result, err, http.StatusOK)
}

func respondAI(c *gin.Context, body any, err error, okStatus int) {
	if err == nil {
		c.JSON(okStatus, body)
		return
	}
	switch {
	case errors.Is(err, xlai.ErrDisabled):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	case errors.Is(err, xlai.ErrInvalidInput), errors.Is(err, xlai.ErrInvalidAction), errors.Is(err, xlai.ErrOutOfScope):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, xlai.ErrActionConflict), errors.Is(err, xlai.ErrActionExists):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, xlai.ErrBudgetExceeded):
		c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
	case errors.Is(err, xlai.ErrInvalidModel), errors.Is(err, xlai.ErrEvidenceNeeded):
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
	default:
		response(c, body, err, okStatus)
	}
}
