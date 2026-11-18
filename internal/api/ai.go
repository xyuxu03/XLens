package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	xlai "github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/project"
)

func withAIPrincipal(c *gin.Context) {
	if principal := principalOf(c); principal != nil {
		c.Request = c.Request.WithContext(xlai.WithPrincipal(c.Request.Context(), xlai.Principal{
			UserID: principal.Username, Role: string(principal.Kind),
		}))
	}
}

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

// discoverAIModels interrogates the endpoint the form currently shows (a
// not-yet-saved base URL / key included) and returns its model catalog for
// the "一键获取模型" picker. Nothing is persisted here.
func (r *Router) discoverAIModels(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	var draft xlai.Config
	if err := c.ShouldBindJSON(&draft); err != nil && err.Error() != "EOF" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
		return
	}
	models, err := r.ai.DiscoverModels(c.Request.Context(), draft)
	respondAI(c, gin.H{"models": models}, err, http.StatusOK)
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
// sources and (when the sink is wired) records the inferred endpoints as
// ai_endpoint_candidate rows — never as canonical endpoint facts.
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

// createAITargetJS runs AI JS->API discovery for a single explicit target:
// the server fetches the site's same-origin JS itself and feeds the
// analyzer. Callers pass either a raw url or an asset_id (its value is
// resolved through the asset store). Results are recorded as
// ai_endpoint_candidate rows with source=agent.
func (r *Router) createAITargetJS(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	if r.targetJS == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "target js analyzer not configured"})
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		URL       string `json:"url"`
		AssetID   string `json:"asset_id"`
	}
	if !bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "project_id is required"})
		return
	}
	target := strings.TrimSpace(req.URL)
	if target == "" {
		if strings.TrimSpace(req.AssetID) == "" {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "url or asset_id is required"})
			return
		}
		if r.svc == nil || r.svc.Queries == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "query service is not configured"})
			return
		}
		a, err := r.svc.Queries.GetAsset(c.Request.Context(), req.AssetID)
		if err != nil || a == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "asset not found"})
			return
		}
		target = a.Value
	}
	result, err := r.targetJS.Analyze(c.Request.Context(), req.ProjectID, target)
	if err == nil {
		r.recordAudit(c, "ai_target_js_created", "ai_run", result.Run.ID, "target="+target)
	}
	respondAI(c, result, err, http.StatusOK)
}

// listAIEndpointCandidates returns AI-inferred endpoint candidates. They are
// clearly marked as inferred and are separate from the canonical endpoint
// table; a candidate is promoted only when a rule parser reproduces it.
func (r *Router) listAIEndpointCandidates(c *gin.Context) {
	if r.svc.Queries == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "query service is not configured"})
		return
	}
	projectID := strings.TrimSpace(c.Query("project_id"))
	if projectID != "" {
		if resolved, err := r.svc.Projects.ResolveID(c.Request.Context(), projectID); err == nil && resolved != "" {
			projectID = resolved
		}
	}
	q := model.EndpointCandidateQuery{
		ProjectID: projectID,
		RunID:     strings.TrimSpace(c.Query("run_id")),
		Limit:     intQuery(c, "limit", 50),
		Offset:    intQuery(c, "offset", 0),
	}
	if raw := strings.TrimSpace(c.Query("promoted")); raw != "" {
		value := raw == "1" || strings.EqualFold(raw, "true")
		q.Promoted = &value
	}
	page, err := r.svc.Queries.ListEndpointCandidates(c.Request.Context(), q)
	response(c, page, err, http.StatusOK)
}

func (r *Router) cancelAIRun(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	withAIPrincipal(c)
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
	withAIPrincipal(c)
	action, err := r.ai.GetAction(c.Request.Context(), c.Param("id"))
	respondAI(c, action, err, http.StatusOK)
}

func (r *Router) listAIActions(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	withAIPrincipal(c)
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
	withAIPrincipal(c)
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
	withAIPrincipal(c)
	run, err := r.ai.GetRun(c.Request.Context(), c.Param("id"))
	respondAI(c, run, err, http.StatusOK)
}

func (r *Router) listAIRuns(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	withAIPrincipal(c)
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
//
// Clients that send Accept: text/event-stream get the turn as it is produced
// (answer tokens + finished tool calls); everyone else gets one JSON body.
func (r *Router) createAIChat(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	withAIPrincipal(c)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, xlai.MaxChatRequestBodyBytes)
	var req xlai.ChatRequest
	if !bind(c, &req) {
		return
	}
	// Chat is global: an empty project_id lets every tool see all projects.
	// ai_run.project_id is a NOT NULL foreign key, so the run metadata still
	// needs a real project; reuse the first one, creating a home if needed.
	if strings.TrimSpace(req.ProjectID) == "" {
		projectID, err := r.aiChatRunProject(c.Request.Context())
		if err != nil {
			respondAI(c, nil, err, http.StatusOK)
			return
		}
		req.RunProjectID = projectID
	}
	if strings.Contains(c.GetHeader("Accept"), "text/event-stream") {
		r.streamAIChat(c, req)
		return
	}
	result, err := r.ai.Chat(c.Request.Context(), req)
	if err == nil {
		r.recordAudit(c, "ai_chat_run", "ai_run", result.Run.ID, "project="+req.RunProjectID)
	}
	respondAI(c, result, err, http.StatusOK)
}

// streamAIChat writes one chat turn as server-sent events. The connection is
// flushed per event so the console can render tokens while the model is still
// generating; a client disconnect cancels the run through the request context.
func (r *Router) streamAIChat(c *gin.Context, req xlai.ChatRequest) {
	w := c.Writer
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// Disable proxy buffering (nginx et al.) so events are not batched.
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	send := func(evt xlai.ChatEvent) {
		payload, err := json.Marshal(evt)
		if err != nil {
			return
		}
		// The event name duplicates evt.Type so plain EventSource clients and
		// fetch-based readers can both dispatch on it.
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evt.Type, payload); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
	}

	result, err := r.ai.ChatStream(c.Request.Context(), req, send)
	if err != nil {
		send(xlai.ChatEvent{Type: xlai.ChatEventError, Error: err.Error()})
		return
	}
	r.recordAudit(c, "ai_chat_run", "ai_run", result.Run.ID, "project="+req.RunProjectID)
	send(xlai.ChatEvent{Type: xlai.ChatEventDone, Response: result})
}

// listAIChatMessages returns the persisted chat transcript so a page refresh
// restores the conversation.
func (r *Router) listAIChatMessages(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	withAIPrincipal(c)
	msgs, err := r.ai.ChatHistoryForProject(c.Request.Context(), c.Query("project_id"), c.Query("conversation_id"), intQuery(c, "limit", 200))
	respondAI(c, gin.H{"items": msgs}, err, http.StatusOK)
}

// clearAIChatMessages deletes the transcript. This is the only path that
// discards conversation history.
func (r *Router) clearAIChatMessages(c *gin.Context) {
	if !r.aiAvailable(c) {
		return
	}
	withAIPrincipal(c)
	n, err := r.ai.ClearChatForProject(c.Request.Context(), c.Query("project_id"), c.Query("conversation_id"))
	respondAI(c, gin.H{"deleted": n}, err, http.StatusOK)
}

// aiChatRunProject returns a project id for the ai_run audit row. The chat
// itself stays global; this only satisfies the foreign key.
func (r *Router) aiChatRunProject(ctx context.Context) (string, error) {
	projects, err := r.svc.Projects.List(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range projects {
		if p.Name == "AI 对话" {
			return p.ID, nil
		}
	}
	if len(projects) > 0 {
		return projects[0].ID, nil
	}
	p, err := r.svc.Projects.Create(ctx, project.CreateProjectRequest{Name: "AI 对话"})
	if err != nil {
		return "", err
	}
	return p.ID, nil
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
	case errors.Is(err, xlai.ErrInvalidModel), errors.Is(err, xlai.ErrEvidenceNeeded), errors.Is(err, xlai.ErrMaxTurns):
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
	default:
		response(c, body, err, okStatus)
	}
}
