// Package api exposes the M4 REST surface (/api/v1): projects, targets
// (parse preview), policies, pipelines, scans (create/estimate/lifecycle/
// results/events/report), assets, endpoints, profiles and auth. It is
// a thin transport over the service layer; no business logic lives here.
package api

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	xlai "github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/user"
	xlmcp "github.com/xyuxu/xlens/internal/mcp"
	"github.com/xyuxu/xlens/internal/notify"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
)

// Router mounts the REST API on a gin engine.
type Router struct {
	svc       *service.Services
	ai        *xlai.Service
	authSvc   *auth.Service
	mcpTokens *auth.MCPTokenService
	mcpPolicy *xlmcp.Policy
	token     string
}

// New builds the Router. A non-empty token is the static master/agent
// credential; user JWT sessions are accepted alongside it when auth is set.
func New(svc *service.Services, authSvc *auth.Service, token string) *Router {
	return &Router{svc: svc, authSvc: authSvc, token: token}
}

// WithAI enables the optional evidence-analysis API without coupling it to the
// scanner service aggregate. Nil leaves AI routes unavailable.
func (r *Router) WithAI(svc *xlai.Service) *Router {
	r.ai = svc
	return r
}

// WithMCPTokens wires the MCP agent-token service (issuance/revocation and
// the service on/off switch). Optional — nil keeps the legacy static-token
// behaviour and hides the console token endpoints behind 503.
func (r *Router) WithMCPTokens(m *auth.MCPTokenService) *Router {
	r.mcpTokens = m
	return r
}

// WithMCPPolicy shares the tool switches and call-audit policy with /mcp.
func (r *Router) WithMCPPolicy(p *xlmcp.Policy) *Router {
	r.mcpPolicy = p
	return r
}

const principalKey = "xlens.principal"

// Mount registers all routes on the engine.
func (r *Router) Mount(e *gin.Engine) {
	// Open group: login, registration and token refresh carry their own
	// credentials.
	open := e.Group("/api/v1")
	open.Use(LoginRateLimit())
	open.POST("/auth/login", r.authLogin)
	open.POST("/auth/register", r.authRegister)
	open.POST("/auth/refreshToken", r.authRefresh)
	open.GET("/auth/setup-status", r.authSetupStatus)

	// WPS inbound webhook: WPS cannot send Bearer/Basic auth, so the
	// unguessable channel id + robot_key are the credentials.
	wps := e.Group("/api/v1")
	wps.Use(LoginRateLimit())
	wps.GET("/webhooks/wps/:id", r.wpsCallbackVerify)
	wps.POST("/webhooks/wps/:id", r.wpsCallback)

	api := e.Group("/api/v1")
	api.Use(r.auth())
	// Projects.
	api.POST("/projects", r.createProject)
	api.GET("/projects", r.listProjects)
	api.GET("/projects/:id", r.getProject)
	api.DELETE("/projects/:id", r.deleteProject)
	api.PATCH("/projects/:id/scope", r.updateProjectScope)
	api.PATCH("/projects/:id/group", r.updateProjectGroup)
	api.PATCH("/projects/:id/egress", r.updateProjectEgress)
	api.PATCH("/projects/:id/auth", r.updateProjectAuth)
	// Targets: parse + normalization preview (no persistence; scans carry
	// their targets inline).
	api.POST("/targets/parse", r.parseTargets)
	// Meta.
	api.GET("/policies", r.listPolicies)
	api.GET("/policies/custom", r.listCustomPolicies)
	api.POST("/policies/custom", r.createCustomPolicy)
	api.GET("/policies/custom/:ref", r.getCustomPolicy)
	api.PUT("/policies/custom/:ref", r.updateCustomPolicy)
	api.DELETE("/policies/custom/:ref", r.deleteCustomPolicy)
	api.GET("/pipelines", r.listPipelines)
	api.GET("/capabilities", r.listCapabilities)
	api.GET("/strategies", r.listStrategies)
	api.GET("/dashboard/overview", r.dashboardOverview)
	api.GET("/events", r.listGlobalEvents)
	api.GET("/system/health", r.systemHealth)
	api.GET("/system/version", r.systemVersion)
	// Outbound-proxy pool: reads are open to every authenticated principal
	// (project creation/scan views need the choices); writes are admin-only
	// below.
	api.GET("/proxies", r.listProxies)
	api.GET("/proxies/:id", r.getProxy)
	api.GET("/settings/proxy-default", r.getDefaultProxy)
	// Custom pipelines (ADR 0010): write ops are admin/master (viewers are
	// blocked from non-GET by the auth middleware).
	api.GET("/converters", r.listConverters)
	api.GET("/pipelines/custom", r.listCustomPipelines)
	api.POST("/pipelines/custom", r.createCustomPipeline)
	api.GET("/pipelines/custom/:ref", r.getCustomPipeline)
	api.PUT("/pipelines/custom/:ref", r.updateCustomPipeline)
	api.DELETE("/pipelines/custom/:ref", r.deleteCustomPipeline)
	api.GET("/pipelines/custom/:ref/export", r.exportCustomPipeline)
	api.POST("/pipelines/validate", r.validatePipeline)
	api.POST("/pipelines/import", r.importPipeline)
	// Periodic schedules (M11).
	api.GET("/schedules", r.listSchedules)
	api.POST("/schedules", r.createSchedule)
	api.GET("/schedules/:ref", r.getSchedule)
	api.PUT("/schedules/:ref", r.updateSchedule)
	api.DELETE("/schedules/:ref", r.deleteSchedule)
	api.POST("/schedules/:ref/enable", r.enableSchedule)
	api.POST("/schedules/:ref/disable", r.disableSchedule)
	api.POST("/schedules/:ref/run", r.runSchedule)
	// Monitor diff: asset changes between the two latest completed runs.
	api.GET("/schedules/:ref/changes", r.scheduleChanges)
	// Notification channels (M11).
	api.GET("/notifications/events", r.listNotifyEvents)
	api.GET("/notifications/channels", r.listChannels)
	api.POST("/notifications/channels", r.createChannel)
	api.GET("/notifications/channels/:ref", r.getChannel)
	api.PUT("/notifications/channels/:ref", r.updateChannel)
	api.DELETE("/notifications/channels/:ref", r.deleteChannel)
	api.POST("/notifications/channels/:ref/test", r.testChannel)
	// Discovery runs (ADR 0009): strategy-driven event-driven graph
	// expansion; reuses the scan machinery end to end.
	api.POST("/discoveries", r.createDiscovery)
	api.GET("/discoveries", r.listDiscoveries)
	api.GET("/discoveries/:id", r.getScan)
	// Scans.
	api.POST("/scans", r.createScan)
	api.POST("/scans/estimate", r.estimateScan)
	api.POST("/scans/batch", r.batchScans)
	api.GET("/scans", r.listScans)
	api.GET("/scans/:id", r.getScan)
	api.GET("/scans/:id/summary", r.scanSummary)
	api.GET("/scans/:id/targets", r.scanTargets)
	api.POST("/scans/:id/pause", r.pauseScan)
	api.POST("/scans/:id/resume", r.resumeScan)
	api.POST("/scans/:id/cancel", r.cancelScan)
	api.POST("/scans/:id/retry", r.retryScan)
	api.POST("/scans/:id/restart", r.restartScan)
	api.DELETE("/scans/:id", r.deleteScan)
	api.POST("/scans/:id/append_stage", r.appendStage)
	api.GET("/scans/:id/results", r.scanResults)
	api.GET("/scans/:id/diff", r.scanDiff)
	api.GET("/scans/:id/report", r.scanReport)
	api.GET("/scans/:id/events", r.scanEvents)
	// Batches: multi-target submissions fan out into independent scans so a
	// noisy target cannot block its siblings.
	api.POST("/batches", r.createBatch)
	api.GET("/batches", r.listBatches)
	api.GET("/batches/:id", r.getBatch)
	api.GET("/batches/:id/results", r.batchResults)
	api.POST("/batches/:id/stop", r.stopBatch)
	// Assets / endpoints.
	api.GET("/assets/counts", r.assetTypeCounts)
	api.GET("/assets", r.listAssets)
	api.GET("/assets/:id", r.getAsset)
	api.GET("/assets/:id/graph", r.getAssetGraph)
	// Optional AI exposure analysis (independent from scan execution).
	api.POST("/ai/runs", r.createAIRun)
	api.POST("/ai/assist/runs", r.createAIAssistRun)
	api.POST("/ai/js/analyze", r.createAIJSAnalyze)
	api.POST("/ai/chat", r.createAIChat)
	api.POST("/ai/runs/:id/cancel", r.cancelAIRun)
	api.GET("/ai/actions", r.listAIActions)
	api.GET("/ai/actions/:id", r.getAIAction)
	api.POST("/ai/actions/:id/approve", r.approveAIAction)
	api.POST("/ai/actions/:id/reject", r.rejectAIAction)
	api.POST("/ai/actions/:id/stop", r.stopAIAction)
	api.GET("/ai/config", r.getAIConfig)
	api.PUT("/ai/config", r.updateAIConfig)
	api.POST("/ai/config/test", r.testAIConfig)
	api.GET("/ai/runs", r.listAIRuns)
	api.GET("/ai/runs/:id", r.getAIRun)
	api.GET("/ai/insights", r.listAIInsights)
	api.GET("/ai/insights/:id", r.getAIInsight)
	// 结果治理（ARL 对齐）: 资产标签与批量删除
	api.POST("/assets/tags", r.updateAssetTags)
	api.POST("/assets/bulk-delete", r.bulkDeleteAssets)
	api.POST("/screenshots", r.captureScreenshot)
	api.GET("/screenshots/asset/:id", r.getAssetScreenshot)
	api.GET("/icp", r.queryICP)
	// Asynchronous ICP lookup tasks (console page): create/list/detail/stop/
	// retry/delete/export.
	api.POST("/icp/tasks", r.createICPTask)
	api.POST("/icp/tasks/batch", r.batchICPTasks)
	api.POST("/icp/tasks/batch_export", r.batchExportICPTasks)
	api.GET("/icp/tasks", r.listICPTasks)
	api.GET("/icp/tasks/:id", r.getICPTask)
	api.POST("/icp/tasks/:id/stop", r.stopICPTask)
	api.POST("/icp/tasks/:id/retry", r.retryICPTask)
	api.DELETE("/icp/tasks/:id", r.deleteICPTask)
	api.GET("/icp/tasks/:id/export", r.exportICPTask)
	// Free OSINT intelligence (GitHub code leaks + NVD CVE search).
	api.GET("/intel/github/status", r.githubStatus)
	api.GET("/intel/github/search", r.githubSearch)
	api.GET("/intel/cve/search", r.cveSearch)
	api.GET("/intel/monitors", r.listIntelMonitors)
	api.POST("/intel/monitors", r.createIntelMonitor)
	api.GET("/intel/monitors/:id", r.getIntelMonitor)
	api.PUT("/intel/monitors/:id", r.updateIntelMonitor)
	api.DELETE("/intel/monitors/:id", r.deleteIntelMonitor)
	api.POST("/intel/monitors/:id/enable", r.enableIntelMonitor)
	api.POST("/intel/monitors/:id/run", r.runIntelMonitor)
	api.GET("/intel/monitors/:id/results", r.intelMonitorResults)
	// 规则库（ARL 对齐）: Nuclei 模板检索/源码/统计 + 内嵌字典预览
	api.GET("/rules/nuclei/templates", r.listNucleiTemplates)
	api.POST("/rules/nuclei/templates", r.createNucleiTemplate)
	api.POST("/rules/nuclei/templates/export", r.exportNucleiTemplates)
	api.GET("/rules/nuclei/template", r.nucleiTemplateSource)
	api.PUT("/rules/nuclei/template", r.updateNucleiTemplate)
	api.DELETE("/rules/nuclei/template", r.deleteNucleiTemplate)
	api.POST("/rules/nuclei/template/toggle", r.setNucleiTemplateEnabled)
	api.GET("/rules/nuclei/template/download", r.downloadNucleiTemplate)
	api.GET("/rules/nuclei/stats", r.nucleiTemplateStats)
	api.POST("/rules/nuclei/upload", r.uploadNucleiTemplates)
	api.POST("/rules/nuclei/sync", r.syncNucleiTemplates)
	api.POST("/rules/nuclei/dry-run", r.dryRunNucleiTemplate)
	// Python PoC 插件库（文件管理，不引入额外扫描运行时）。
	api.GET("/rules/pocs", r.listPoCPlugins)
	api.POST("/rules/pocs", r.createPoCPlugin)
	api.GET("/rules/pocs/source", r.pocPluginSource)
	api.PUT("/rules/pocs/source", r.savePoCPluginSource)
	api.DELETE("/rules/pocs", r.deletePoCPlugin)
	api.POST("/rules/pocs/delete", r.deletePoCPlugins)
	api.POST("/rules/pocs/upload", r.uploadPoCPlugin)
	api.POST("/rules/pocs/export", r.exportPoCPlugins)
	api.GET("/rules/pocs/template", r.downloadPoCTemplate)
	api.POST("/rules/pocs/sync", r.syncPoCPlugins)
	// 指纹库（ARL 指纹管理对齐）
	api.GET("/rules/fingerprints", r.listFingerprints)
	api.POST("/rules/fingerprints", r.createFingerprint)
	api.PUT("/rules/fingerprints/:id", r.updateFingerprint)
	api.POST("/rules/fingerprints/delete", r.deleteFingerprints)
	api.POST("/rules/fingerprints/import", r.importFingerprints)
	api.GET("/rules/fingerprints/export", r.exportFingerprints)
	// Nuclei 误报黑名单：保留原始观测，默认从资产查询中抑制。
	api.GET("/rules/false-positives", r.listFalsePositives)
	api.POST("/rules/false-positives", r.createFalsePositive)
	api.PUT("/rules/false-positives/:id", r.updateFalsePositive)
	api.DELETE("/rules/false-positives/:id", r.deleteFalsePositive)
	api.GET("/rules/dictionaries", r.listDictionaries)
	api.PUT("/rules/dictionaries", r.saveDictionary)
	api.POST("/rules/dictionaries/upload", r.uploadDictionary)
	api.GET("/rules/dictionaries/preview", r.previewDictionary)
	api.GET("/rules/dictionaries/content", r.dictionarySource)
	api.GET("/rules/dictionaries/export", r.exportDictionary)
	api.GET("/urls", r.listURLs)
	api.GET("/endpoints", r.listEndpoints)
	api.GET("/endpoints/:id", r.getEndpoint)
	api.GET("/apis", r.listAPIs)
	api.GET("/webapp-apis", r.webappAPIs)
	// Profiles.
	api.GET("/profiles/domain", r.domainProfile)
	api.GET("/profiles/ip", r.ipProfile)
	api.GET("/profiles/cidr", r.cidrProfile)
	api.GET("/profiles/webapp", r.webappProfile)
	api.GET("/profiles/service", r.serviceProfile)
	// Session.
	api.GET("/auth/getUserInfo", r.authUserInfo)

	// User management: system_admin only (ADR 0007 §6); the master token
	// (agent credential) deliberately cannot manage accounts.
	userAdmin := e.Group("/api/v1")
	userAdmin.Use(r.auth(), requireSystemAdmin())
	userAdmin.GET("/users", r.listUsers)
	userAdmin.POST("/users", r.createUser)
	userAdmin.PATCH("/users/:id", r.patchUser)
	// MCP agent credentials: issuance/revocation is an admin operation, so
	// it shares the system_admin gate (agents cannot mint agents).
	userAdmin.GET("/mcp/config", r.mcpConfig)
	userAdmin.POST("/mcp/config", r.mcpSetConfig)
	userAdmin.GET("/mcp/policy", r.mcpToolPolicy)
	userAdmin.PATCH("/mcp/policy", r.mcpSetToolPolicy)
	userAdmin.PUT("/mcp/tools/:name", r.mcpSetToolEnabled)
	userAdmin.GET("/mcp/tokens", r.mcpListTokens)
	userAdmin.POST("/mcp/token", r.mcpCreateToken)
	userAdmin.PATCH("/mcp/token/:id", r.mcpUpdateToken)
	userAdmin.DELETE("/mcp/token/:id", r.mcpDeleteToken)
	// Audit log (批次 5): security-relevant operations, system_admin-only.
	userAdmin.GET("/audit-logs", r.listAuditLogs)
	// Outbound-proxy pool management (console-configured; no yaml): writes
	// are system_admin-only like the rest of the admin surface.
	userAdmin.POST("/proxies", r.createProxy)
	userAdmin.PUT("/proxies/:id", r.updateProxy)
	userAdmin.DELETE("/proxies/:id", r.deleteProxy)
	userAdmin.PUT("/settings/proxy-default", r.setDefaultProxy)
	userAdmin.GET("/settings/scan", r.getScanRuntimeConfig)
	userAdmin.PUT("/settings/scan", r.updateScanRuntimeConfig)
	// 全局 CDN 识别规则（CIDR + CNAME 后缀）。
	userAdmin.GET("/rules/cdns", r.listCDNRules)
	userAdmin.POST("/rules/cdns", r.createCDNRule)
	userAdmin.POST("/rules/cdns/delete", r.deleteCDNRules)
	userAdmin.POST("/rules/cdns/test", r.testCDNRule)
	userAdmin.GET("/rules/cdns/:id", r.getCDNRule)
	userAdmin.PUT("/rules/cdns/:id", r.updateCDNRule)
	userAdmin.DELETE("/rules/cdns/:id", r.deleteCDNRule)
	// SQLite 备份、恢复与发布信息。
	userAdmin.POST("/system/update-check", r.systemUpdateCheck)
	userAdmin.GET("/system/backups", r.listSystemBackups)
	userAdmin.POST("/system/backups", r.createSystemBackup)
	userAdmin.GET("/system/backups/:name/download", r.downloadSystemBackup)
	userAdmin.DELETE("/system/backups/:name", r.deleteSystemBackup)
	userAdmin.POST("/system/restore", r.restoreSystemBackup)
}

// auth accepts either the static master token (agent credential, full admin)
// or a user JWT access token, and enforces viewer read-only.
func (r *Router) auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		// No credentials configured at all (token empty, accounts off):
		// permissive mode for local/dev runs.
		if r.token == "" && r.authSvc == nil {
			c.Request = c.Request.WithContext(audit.WithActor(c.Request.Context(), "local", audit.KindSystem))
			c.Next()
			return
		}
		h := c.GetHeader("Authorization")
		var principal *auth.Principal
		switch {
		case r.token != "" && subtle.ConstantTimeCompare([]byte(h), []byte("Bearer "+r.token)) == 1:
			principal = &auth.Principal{Kind: user.RoleAdmin, IsAgent: true, Username: "agent"}
		case r.authSvc != nil && strings.HasPrefix(h, "Bearer "):
			p, err := r.authSvc.VerifyAccess(strings.TrimPrefix(h, "Bearer "))
			if err != nil {
				c.Header("WWW-Authenticate", "Bearer")
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
			principal = p
		default:
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		// Viewer role: read-only.
		if principal.Kind == user.RoleViewer && c.Request.Method != http.MethodGet &&
			c.Request.Method != http.MethodHead && c.Request.Method != http.MethodOptions {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "viewer role is read-only"})
			return
		}
		c.Set(principalKey, principal)
		// Propagate the principal to service-level audit records (批次 5):
		// scope/egress/delete writes read the actor back from the context.
		kind := audit.KindUser
		if principal.IsAgent {
			kind = audit.KindAgent
		}
		c.Request = c.Request.WithContext(audit.WithActor(c.Request.Context(), principal.Username, kind))
		c.Next()
	}
}

// recordAudit writes an API-level audit entry: the actor is the authenticated
// principal ("local" for the permissive no-auth mode), plus the client IP.
// Fire-and-forget; never fails the request.
func (r *Router) recordAudit(c *gin.Context, action, objectType, objectID, detail string) {
	e := &audit.Entry{
		Action: action, ObjectType: objectType, ObjectID: objectID,
		Detail: detail, IP: c.ClientIP(),
	}
	if p := principalOf(c); p != nil {
		e.Actor, e.ActorKind = p.Username, audit.KindUser
		if p.IsAgent {
			e.ActorKind = audit.KindAgent
		}
	} else {
		e.Actor, e.ActorKind = "local", audit.KindSystem
	}
	r.svc.Audit.RecordEntry(e)
}

// recordAuditAs writes an entry with an explicit actor — for open-group
// routes (login/register) where no authenticated principal exists yet; the
// claimed username is the actor.
func (r *Router) recordAuditAs(c *gin.Context, actor, action, objectType, objectID, detail string) {
	r.svc.Audit.RecordEntry(&audit.Entry{
		Actor: actor, ActorKind: audit.KindUser,
		Action: action, ObjectType: objectType, ObjectID: objectID,
		Detail: detail, IP: c.ClientIP(),
	})
}

func principalOf(c *gin.Context) *auth.Principal {
	p, _ := c.Get(principalKey)
	pr, _ := p.(*auth.Principal)
	return pr
}

// secretHidden reports whether the requesting principal must see secret
// asset material masked (the viewer role; agents and admins — and the
// no-auth local mode — see cleartext).
func secretHidden(c *gin.Context) bool {
	p := principalOf(c)
	return p != nil && p.Kind == user.RoleViewer
}

// requireSystemAdmin gates a route group to system_admin principals.
func requireSystemAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := principalOf(c)
		if p == nil || !p.CanManageUsers() {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "system_admin role required"})
			return
		}
		c.Next()
	}
}

// ---------------------------------------------------------------------------
// Auth / users
// ---------------------------------------------------------------------------

func (r *Router) authLogin(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		UserName string `json:"userName"`
		Password string `json:"password"`
	}
	if !bind(c, &req) {
		return
	}
	session, err := r.authSvc.Login(c.Request.Context(), req.UserName, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrNoUsers):
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		case errors.Is(err, auth.ErrUserDisabled):
			r.recordAuditAs(c, req.UserName, audit.ActionLoginFailed, "user", req.UserName, "disabled")
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		default:
			r.recordAuditAs(c, req.UserName, audit.ActionLoginFailed, "user", req.UserName, "invalid credentials")
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid username or password"})
		}
		return
	}
	r.recordAuditAs(c, req.UserName, audit.ActionLoginSuccess, "user", req.UserName, "")
	c.JSON(http.StatusOK, session)
}

func (r *Router) authRefresh(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		RefreshToken string `json:"refreshToken"`
	}
	if !bind(c, &req) {
		return
	}
	session, err := r.authSvc.Refresh(c.Request.Context(), req.RefreshToken)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
		return
	}
	c.JSON(http.StatusOK, session)
}

// authRegister is the open registration endpoint (ADR 0007 §6): the first
// account atomically becomes system_admin, later ones viewer.
func (r *Router) authRegister(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		UserName string `json:"userName"`
		Password string `json:"password"`
	}
	if !bind(c, &req) {
		return
	}
	session, err := r.authSvc.Register(c.Request.Context(), req.UserName, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrRegistrationClosed):
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		case errors.Is(err, user.ErrConflict):
			c.JSON(http.StatusConflict, gin.H{"error": "username already exists"})
		case auth.IsBadRequest(err):
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	r.recordAuditAs(c, req.UserName, audit.ActionRegistered, "user", req.UserName, "first boot setup")
	c.JSON(http.StatusOK, session)
}

// authSetupStatus reports whether the first-boot setup (system_admin
// bootstrap) is already done; drives the frontend initialization wizard.
func (r *Router) authSetupStatus(c *gin.Context) {
	if r.authSvc == nil {
		// Account system not enabled: nothing to set up.
		c.JSON(http.StatusOK, gin.H{"initialized": true})
		return
	}
	ok, err := r.authSvc.Initialized(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"initialized": ok})
}

func (r *Router) authUserInfo(c *gin.Context) {
	p := principalOf(c)
	if p == nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	c.JSON(http.StatusOK, r.authSvc.UserInfoFor(p))
}

func (r *Router) listUsers(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	users, err := r.authSvc.List(c.Request.Context())
	response(c, users, err, http.StatusOK)
}

func (r *Router) createUser(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if !bind(c, &req) {
		return
	}
	if req.Role == "" {
		req.Role = string(user.RoleViewer)
	}
	u, err := r.authSvc.CreateUser(c.Request.Context(), req.Username, req.Password, user.Role(req.Role))
	if err == nil {
		r.recordAudit(c, audit.ActionUserCreated, "user", u.ID, req.Username+" role="+req.Role)
	}
	response(c, u, err, http.StatusCreated)
}

func (r *Router) patchUser(c *gin.Context) {
	if r.authSvc == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account system not configured"})
		return
	}
	var req struct {
		Password *string `json:"password,omitempty"`
		Role     *string `json:"role,omitempty"`
		Disabled *bool   `json:"disabled,omitempty"`
	}
	if !bind(c, &req) {
		return
	}
	ctx := c.Request.Context()
	id := c.Param("id")
	switch {
	case req.Password != nil:
		err := r.authSvc.SetPassword(ctx, id, *req.Password)
		if err == nil {
			r.recordAudit(c, audit.ActionUserUpdated, "user", id, "password changed")
		}
		response(c, nil, err, http.StatusOK)
	case req.Role != nil:
		err := r.authSvc.SetRole(ctx, id, user.Role(*req.Role))
		if err == nil {
			r.recordAudit(c, audit.ActionUserUpdated, "user", id, "role="+*req.Role)
		}
		response(c, nil, err, http.StatusOK)
	case req.Disabled != nil:
		err := r.authSvc.SetDisabled(ctx, id, *req.Disabled)
		if err == nil {
			r.recordAudit(c, audit.ActionUserUpdated, "user", id, fmt.Sprintf("disabled=%v", *req.Disabled))
		}
		response(c, nil, err, http.StatusOK)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to update"})
	}
}

// ---------------------------------------------------------------------------
// MCP agent credentials
// ---------------------------------------------------------------------------

func (r *Router) mcpConfig(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"enabled":       r.mcpTokens.Enabled(),
		"mcp_path":      "/mcp/core",
		"advanced_path": "/mcp",
		"token_store":   r.mcpTokens.Available(),
		"master_token":  r.token != "",
	})
}

func (r *Router) mcpSetConfig(c *gin.Context) {
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !bind(c, &req) {
		return
	}
	if req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled is required"})
		return
	}
	r.mcpTokens.SetEnabled(*req.Enabled)
	if r.mcpPolicy != nil {
		if err := r.mcpPolicy.SetEnabled(c.Request.Context(), *req.Enabled); err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
	}
	enabled := "enabled"
	if !*req.Enabled {
		enabled = "disabled"
	}
	r.recordAudit(c, audit.ActionMCPTokensToggled, "mcp", "config", "MCP service "+enabled)
	c.JSON(http.StatusOK, gin.H{"success": true, "enabled": *req.Enabled})
}

func (r *Router) mcpToolPolicy(c *gin.Context) {
	if r.mcpPolicy == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "MCP policy is not configured"})
		return
	}
	cfg, err := r.mcpPolicy.Config(c.Request.Context())
	response(c, cfg, err, http.StatusOK)
}

func (r *Router) mcpSetToolPolicy(c *gin.Context) {
	if r.mcpPolicy == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "MCP policy is not configured"})
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !bind(c, &req) {
		return
	}
	if req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled is required"})
		return
	}
	if err := r.mcpPolicy.SetEnabled(c.Request.Context(), *req.Enabled); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.mcpTokens.SetEnabled(*req.Enabled)
	r.recordAudit(c, audit.ActionMCPTokensToggled, "mcp", "policy", fmt.Sprintf("enabled=%v", *req.Enabled))
	r.mcpToolPolicy(c)
}

func (r *Router) mcpSetToolEnabled(c *gin.Context) {
	if r.mcpPolicy == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "MCP policy is not configured"})
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !bind(c, &req) {
		return
	}
	if req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled is required"})
		return
	}
	if err := r.mcpPolicy.SetToolEnabled(c.Request.Context(), c.Param("name"), *req.Enabled); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	r.recordAudit(c, "mcp_tool_policy_updated", "mcp_tool", c.Param("name"), fmt.Sprintf("enabled=%v", *req.Enabled))
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (r *Router) mcpListTokens(c *gin.Context) {
	tokens, err := r.mcpTokens.List(c.Request.Context())
	response(c, tokens, err, http.StatusOK)
}

func (r *Router) mcpCreateToken(c *gin.Context) {
	var req struct {
		Name         string     `json:"name"`
		AllowedTools []string   `json:"allowed_tools"`
		ExpiresAt    *time.Time `json:"expires_at"`
	}
	if !bind(c, &req) {
		return
	}
	issued, err := r.mcpTokens.IssueWithOptions(c.Request.Context(), strings.TrimSpace(req.Name), auth.IssueOptions{
		AllowedTools: req.AllowedTools,
		ExpiresAt:    req.ExpiresAt,
	})
	if err != nil {
		mapError(c, err)
		return
	}
	r.recordAudit(c, audit.ActionMCPTokenIssued, "mcp_token", issued.ID, issued.Name)
	base := requestBase(c)
	url := base + "/mcp/core"
	c.JSON(http.StatusCreated, gin.H{
		"success":         true,
		"name":            issued.Name,
		"token":           issued.Plaintext,
		"url":             url,
		"opencode_config": opencodeSnippet(url, issued.Plaintext),
		"hint":            "Token 明文仅此一次可见，请立即保存；关闭后无法再次查看。",
	})
}

func (r *Router) mcpUpdateToken(c *gin.Context) {
	var req struct {
		AllowedTools []string   `json:"allowed_tools"`
		ExpiresAt    *time.Time `json:"expires_at"`
		Disabled     bool       `json:"disabled"`
	}
	if !bind(c, &req) {
		return
	}
	if err := r.mcpTokens.UpdatePolicy(c.Request.Context(), c.Param("id"), auth.IssueOptions{
		AllowedTools: req.AllowedTools,
		ExpiresAt:    req.ExpiresAt,
	}, req.Disabled); err != nil {
		mapError(c, err)
		return
	}
	r.recordAudit(c, "mcp_token_policy_updated", "mcp_token", c.Param("id"), fmt.Sprintf("disabled=%v", req.Disabled))
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (r *Router) mcpDeleteToken(c *gin.Context) {
	if err := r.mcpTokens.Revoke(c.Request.Context(), c.Param("id")); err != nil {
		mapError(c, err)
		return
	}
	r.recordAudit(c, audit.ActionMCPTokenRevoked, "mcp_token", c.Param("id"), "")
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// listAuditLogs is the system_admin audit read surface (批次 5). Filters:
// action, actor, object_type, object_id, since, until (RFC3339 or
// YYYY-MM-DD), limit (default 100, max 500), offset. with_total=1 returns
// the paginated envelope {items, total}; the default is a bare array.
func (r *Router) listAuditLogs(c *gin.Context) {
	q, err := service.ParseAuditQuery(
		c.Query("action"), c.Query("actor"), c.Query("object_type"), c.Query("object_id"),
		c.Query("since"), c.Query("until"), c.Query("limit"), c.Query("offset"))
	if err != nil {
		mapError(c, err)
		return
	}
	if c.Query("with_total") == "1" {
		total, err := r.svc.Audit.Count(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		items, err := r.svc.Audit.List(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		if items == nil {
			items = []*audit.Entry{}
		}
		c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
		return
	}
	items, err := r.svc.Audit.List(c.Request.Context(), q)
	response(c, items, err, http.StatusOK)
}

// requestBase reconstructs the external base URL (scheme://host) honouring a
// reverse proxy's X-Forwarded-* headers, falling back to the request Host.
func requestBase(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if p := c.GetHeader("X-Forwarded-Proto"); p != "" {
		scheme = p
	}
	host := c.Request.Host
	if p := c.GetHeader("X-Forwarded-Host"); p != "" {
		host = p
	}
	return scheme + "://" + host
}

// opencodeSnippet renders a ready-to-paste opencode MCP server block.
func opencodeSnippet(url, token string) string {
	return "{\n" +
		"  \"mcp\": {\n" +
		"    \"xlens\": {\n" +
		"      \"type\": \"remote\",\n" +
		"      \"url\": \"" + url + "\",\n" +
		"      \"headers\": { \"Authorization\": \"Bearer " + token + "\" }\n" +
		"    }\n" +
		"  }\n" +
		"}"
}

// ---------------------------------------------------------------------------
// Projects
// ---------------------------------------------------------------------------

func (r *Router) createProject(c *gin.Context) {
	var req service.CreateProjectRequest
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.Create(c.Request.Context(), req)
	response(c, p, err, http.StatusCreated)
}

func (r *Router) listProjects(c *gin.Context) {
	ps, err := r.svc.Projects.List(c.Request.Context())
	response(c, ps, err, http.StatusOK)
}

func (r *Router) getProject(c *gin.Context) {
	p, err := r.svc.Projects.Get(c.Request.Context(), c.Param("id"))
	response(c, p, err, http.StatusOK)
}

// deleteProject removes the project and everything it owns; channels bound
// to it are detached (not destroyed). 409 while scans are active.
func (r *Router) deleteProject(c *gin.Context) {
	if err := r.svc.Projects.Delete(c.Request.Context(), c.Param("id")); err != nil {
		mapError(c, err)
		return
	}
	c.JSON(http.StatusNoContent, nil)
}

func (r *Router) updateProjectScope(c *gin.Context) {
	var req struct {
		ScopeDomains []string `json:"scope_domains"`
		ScopeCIDRs   []string `json:"scope_cidrs"`
	}
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.UpdateScope(c.Request.Context(), c.Param("id"), req.ScopeDomains, req.ScopeCIDRs)
	response(c, p, err, http.StatusOK)
}

func (r *Router) updateProjectGroup(c *gin.Context) {
	var req struct {
		Group string `json:"group"`
	}
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.UpdateGroup(c.Request.Context(), c.Param("id"), req.Group)
	response(c, p, err, http.StatusOK)
}

func (r *Router) updateProjectEgress(c *gin.Context) {
	var req struct {
		EgressPolicy map[string]any `json:"egress_policy"`
	}
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.UpdateEgress(c.Request.Context(), c.Param("id"), req.EgressPolicy)
	response(c, p, err, http.StatusOK)
}

// updateProjectAuth stores the project's HTTP auth material (headers +
// cookies) applied to web-facing scans: behind-login assets become reachable
// by http_probe / crawl / vuln_scan.
func (r *Router) updateProjectAuth(c *gin.Context) {
	var req struct {
		Auth map[string]any `json:"auth"`
	}
	if !bind(c, &req) {
		return
	}
	p, err := r.svc.Projects.UpdateAuth(c.Request.Context(), c.Param("id"), req.Auth)
	response(c, p, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Targets
// ---------------------------------------------------------------------------

func (r *Router) parseTargets(c *gin.Context) {
	var req struct {
		Targets []string `json:"targets"`
	}
	if !bind(c, &req) {
		return
	}
	c.JSON(http.StatusOK, r.svc.Scans.ParseTargets(req.Targets))
}

// ---------------------------------------------------------------------------
// Meta
// ---------------------------------------------------------------------------

func (r *Router) listPolicies(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"presets": service.ListPolicies()})
}

func (r *Router) policyStoreReady(c *gin.Context) bool {
	if r.svc.Policies == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "policy store not configured"})
		return false
	}
	return true
}

func (r *Router) listCustomPolicies(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	items, err := r.svc.Policies.List(c.Request.Context(), c.Query("project_id"))
	if err == nil && items == nil {
		items = []*model.PolicyDefinition{}
	}
	response(c, items, err, http.StatusOK)
}

func (r *Router) createCustomPolicy(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		service.PolicyRequest
	}
	if !bind(c, &req) {
		return
	}
	item, err := r.svc.Policies.Create(c.Request.Context(), req.ProjectID, req.PolicyRequest)
	if err == nil {
		r.recordAudit(c, "policy_created", "scan_policy", item.ID, item.Name)
	}
	response(c, item, err, http.StatusCreated)
}

func (r *Router) getCustomPolicy(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	item, err := r.svc.Policies.Get(c.Request.Context(), c.Query("project_id"), c.Param("ref"))
	response(c, item, err, http.StatusOK)
}

func (r *Router) updateCustomPolicy(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		service.PolicyRequest
	}
	if !bind(c, &req) {
		return
	}
	item, err := r.svc.Policies.Update(c.Request.Context(), req.ProjectID, c.Param("ref"), req.PolicyRequest)
	if err == nil {
		r.recordAudit(c, "policy_updated", "scan_policy", item.ID, item.Name)
	}
	response(c, item, err, http.StatusOK)
}

func (r *Router) deleteCustomPolicy(c *gin.Context) {
	if !r.policyStoreReady(c) {
		return
	}
	item, err := r.svc.Policies.Get(c.Request.Context(), c.Query("project_id"), c.Param("ref"))
	if err == nil {
		err = r.svc.Policies.Delete(c.Request.Context(), c.Query("project_id"), c.Param("ref"))
	}
	if err == nil {
		r.recordAudit(c, "policy_deleted", "scan_policy", item.ID, item.Name)
	}
	response(c, nil, err, http.StatusNoContent)
}

func (r *Router) listPipelines(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"pipelines": service.ListPipelines()})
}

func (r *Router) listCapabilities(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"capabilities":                   service.ListCapabilities(),
		"proxy_configured":               r.svc.ProxyConfigured(),
		"subfinder_providers_configured": r.svc.SubfinderConfigured,
		"vuln_configured":                r.svc.VulnConfigured,
		"vuln_template_dirs":             r.svc.VulnTemplateDirs,
	})
}

func (r *Router) listStrategies(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"strategies": service.ListStrategies()})
}

// ---------------------------------------------------------------------------
// Custom pipelines (ADR 0010)
// ---------------------------------------------------------------------------

func (r *Router) listConverters(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"converters": service.ListConverters()})
}

// pipelineStoreReady guards endpoints that require the pipeline persistence.
func (r *Router) pipelineStoreReady(c *gin.Context) bool {
	if r.svc.Pipelines == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "pipeline store not configured"})
		return false
	}
	return true
}

func (r *Router) listCustomPipelines(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	list, err := r.svc.Pipelines.List(c.Request.Context(), r.resolvePID(c))
	response(c, list, err, http.StatusOK)
}

func (r *Router) getCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	d, err := r.svc.Pipelines.Get(c.Request.Context(), c.Param("ref"))
	response(c, d, err, http.StatusOK)
}

func (r *Router) createCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	var req service.PipelineRequest
	if !bind(c, &req) {
		return
	}
	d, err := r.svc.Pipelines.Create(c.Request.Context(), req)
	response(c, d, err, http.StatusCreated)
}

func (r *Router) updateCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	var req service.PipelineRequest
	if !bind(c, &req) {
		return
	}
	d, err := r.svc.Pipelines.Update(c.Request.Context(), c.Param("ref"), req)
	response(c, d, err, http.StatusOK)
}

func (r *Router) deleteCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	err := r.svc.Pipelines.Delete(c.Request.Context(), c.Param("ref"))
	response(c, gin.H{"deleted": true}, err, http.StatusOK)
}

// validatePipeline dry-compiles a spec (no persistence) for console/agent
// preview: diagnostics carry candidate names for self-correction.
func (r *Router) validatePipeline(c *gin.Context) {
	if r.svc.Pipelines == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "pipeline store not configured"})
		return
	}
	var req service.PipelineRequest
	if !bind(c, &req) {
		return
	}
	res, err := r.svc.Pipelines.ValidateSpec(req.Spec)
	if err != nil {
		mapError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// importPipeline accepts a raw YAML spec body and persists it.
func (r *Router) importPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "read body: " + err.Error()})
		return
	}
	d, err := r.svc.Pipelines.ImportYAML(c.Request.Context(), body)
	response(c, d, err, http.StatusCreated)
}

func (r *Router) exportCustomPipeline(c *gin.Context) {
	if !r.pipelineStoreReady(c) {
		return
	}
	b, err := r.svc.Pipelines.ExportYAML(c.Request.Context(), c.Param("ref"))
	if err != nil {
		mapError(c, err)
		return
	}
	c.Data(http.StatusOK, "application/yaml; charset=utf-8", b)
}

// ---------------------------------------------------------------------------
// Periodic schedules (M11)
// ---------------------------------------------------------------------------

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
	var req service.CreateScheduleRequest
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
	var req service.CreateScheduleRequest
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

func (r *Router) notifyStoreReady(c *gin.Context) bool {
	if r.svc.Notifications == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "notification store not configured"})
		return false
	}
	return true
}

func (r *Router) listNotifyEvents(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"events": service.EventCatalog(), "kinds": notify.Kinds()})
}

func (r *Router) listChannels(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	list, err := r.svc.Notifications.List(c.Request.Context(), r.resolvePID(c))
	response(c, list, err, http.StatusOK)
}

func (r *Router) getChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	ch, err := r.svc.Notifications.Get(c.Request.Context(), c.Param("ref"))
	response(c, ch, err, http.StatusOK)
}

func (r *Router) createChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	var req service.NotificationChannelRequest
	if !bind(c, &req) {
		return
	}
	ch, err := r.svc.Notifications.Create(c.Request.Context(), req)
	response(c, ch, err, http.StatusCreated)
}

func (r *Router) updateChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	var req service.NotificationChannelRequest
	if !bind(c, &req) {
		return
	}
	ch, err := r.svc.Notifications.Update(c.Request.Context(), c.Param("ref"), req)
	response(c, ch, err, http.StatusOK)
}

func (r *Router) deleteChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	err := r.svc.Notifications.Delete(c.Request.Context(), c.Param("ref"))
	response(c, gin.H{"deleted": true}, err, http.StatusOK)
}

func (r *Router) testChannel(c *gin.Context) {
	if !r.notifyStoreReady(c) {
		return
	}
	err := r.svc.Notifications.Test(c.Request.Context(), c.Param("ref"))
	if err != nil {
		response(c, nil, err, http.StatusBadGateway)
		return
	}
	response(c, gin.H{"sent": true}, nil, http.StatusOK)
}

// createDiscovery starts a discovery run (ADR 0009): targets + strategy →
// the strategy template materializes with feedback budgets; expansions beyond
// the estimate budget keep the two-phase confirmation flow (202).
func (r *Router) createDiscovery(c *gin.Context) {
	var req service.CreateScanRequest
	if !bind(c, &req) {
		return
	}
	if req.Strategy == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "strategy is required"})
		return
	}
	req.Pipeline = ""
	res, err := r.svc.Scans.Create(c.Request.Context(), req)
	if errors.Is(err, service.ErrConfirmationRequired) {
		c.JSON(http.StatusAccepted, res)
		return
	}
	response(c, res, err, http.StatusCreated)
}

func (r *Router) listDiscoveries(c *gin.Context) {
	scans, err := r.svc.Scans.ListDiscoveries(c.Request.Context(), r.resolvePID(c), intQuery(c, "limit", 100))
	response(c, scans, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Scans
// ---------------------------------------------------------------------------

func (r *Router) createScan(c *gin.Context) {
	var req service.CreateScanRequest
	if !bind(c, &req) {
		return
	}
	res, err := r.svc.Scans.Create(c.Request.Context(), req)
	if errors.Is(err, service.ErrConfirmationRequired) {
		c.JSON(http.StatusAccepted, res)
		return
	}
	response(c, res, err, http.StatusCreated)
}

// ---------------------------------------------------------------------------
// Batches (multi-target fan-out)
// ---------------------------------------------------------------------------

func (r *Router) createBatch(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	var req service.CreateBatchRequest
	if !bind(c, &req) {
		return
	}
	if req.ProjectID == "" {
		req.ProjectID = r.resolvePID(c)
	}
	view, err := r.svc.Batches.Create(c.Request.Context(), req)
	response(c, view, err, http.StatusCreated)
}

func (r *Router) listBatches(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	items, err := r.svc.Batches.List(c.Request.Context(), r.resolvePID(c), intQuery(c, "limit", 100), intQuery(c, "offset", 0))
	response(c, gin.H{"items": items}, err, http.StatusOK)
}

func (r *Router) getBatch(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	view, err := r.svc.Batches.Get(c.Request.Context(), c.Param("id"))
	response(c, view, err, http.StatusOK)
}

func (r *Router) batchResults(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	res, err := r.svc.Batches.Results(c.Request.Context(), c.Param("id"))
	response(c, res, err, http.StatusOK)
}

func (r *Router) stopBatch(c *gin.Context) {
	if r.svc.Batches == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "batch support is not configured"})
		return
	}
	view, err := r.svc.Batches.Stop(c.Request.Context(), c.Param("id"))
	response(c, view, err, http.StatusOK)
}

func (r *Router) estimateScan(c *gin.Context) {
	var req service.CreateScanRequest
	if !bind(c, &req) {
		return
	}
	res, err := r.svc.Scans.Estimate(c.Request.Context(), req)
	response(c, res, err, http.StatusOK)
}

func (r *Router) listScans(c *gin.Context) {
	q := model.ScanQuery{
		ProjectID: r.resolvePID(c),
		BatchID:   c.Query("batch_id"),
		Limit:     intQuery(c, "limit", 100),
		Offset:    intQuery(c, "offset", 0),
	}
	if st := c.Query("status"); st != "" && model.ScanStatus(st).Valid() {
		q.Statuses = []model.ScanStatus{model.ScanStatus(st)}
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
		c.JSON(http.StatusOK, gin.H{"items": scans, "total": total, "offset": q.Offset, "limit": q.Limit})
		return
	}
	scans, err := r.svc.Scans.List(c.Request.Context(), q)
	response(c, scans, err, http.StatusOK)
}

func (r *Router) getScan(c *gin.Context) {
	sc, err := r.svc.Scans.Get(c.Request.Context(), c.Param("id"))
	response(c, sc, err, http.StatusOK)
}

// scanDiff returns the new assets a scan discovered (M11 new-asset diff).
func (r *Router) scanDiff(c *gin.Context) {
	diff, err := r.svc.Scans.Diff(c.Request.Context(), c.Param("id"))
	if err == nil && diff != nil && secretHidden(c) {
		nd := *diff
		nd.Assets = asset.MaskedAssets(nd.Assets)
		diff = &nd
	}
	response(c, diff, err, http.StatusOK)
}

// scanReport exports the M11d scan report (md/json/html) as a file download.
func (r *Router) scanReport(c *gin.Context) {
	var opts []service.ReportOption
	if secretHidden(c) {
		opts = append(opts, service.WithSecretMasking())
	}
	rep, err := r.svc.Scans.Report(c.Request.Context(), c.Param("id"), c.Query("format"), opts...)
	if err != nil {
		mapError(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+rep.Filename+`"`)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, rep.MIME, rep.Body)
}

// scanSummary returns per-type asset counts + aggregate progress for the
// scan overview tab (exact counts, independent of result pagination).
func (r *Router) scanSummary(c *gin.Context) {
	sum, err := r.svc.Scans.Summary(c.Request.Context(), c.Param("id"))
	response(c, sum, err, http.StatusOK)
}

// scanTargets returns the scan's target set (with per-type counts) and one
// page of targets (seq cursor pagination: from/next_seq).
func (r *Router) scanTargets(c *gin.Context) {
	tv, err := r.svc.Scans.Targets(c.Request.Context(), c.Param("id"), intQuery(c, "from", 0), intQuery(c, "limit", 200))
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

// deleteScan removes a terminal scan's records; discovered assets stay
// (project asset graph). Non-terminal scans are rejected with 409.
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
	res, err := r.svc.Scans.Results(c.Request.Context(), c.Param("id"),
		c.Query("type"), intQuery(c, "limit", 500), intQuery(c, "offset", 0), c.Query("with_total") == "1")
	if err == nil && res != nil && secretHidden(c) {
		nr := *res
		nr.Assets = asset.MaskedAssets(nr.Assets)
		nr.Observations = model.MaskedObservations(nr.Observations)
		res = &nr
	}
	response(c, res, err, http.StatusOK)
}

func (r *Router) scanEvents(c *gin.Context) {
	events, err := r.svc.Scans.Events(c.Request.Context(), c.Param("id"), int64Query(c, "since", 0), intQuery(c, "limit", 200))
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

func (r *Router) listAssets(c *gin.Context) {
	q := asset.AssetQuery{
		ProjectID:         c.Query("project_id"),
		Search:            c.Query("search"),
		Tag:               c.Query("tag"),
		ScanID:            c.Query("scan_id"),
		Source:            c.Query("source"),
		Severity:          c.Query("severity"),
		IncludeSuppressed: c.Query("include_suppressed") == "1" || c.Query("include_suppressed") == "true",
		Since:             timeQuery(c, "since"),
		LastSeenSince:     timeQuery(c, "last_seen_since"),
		Attrs:             map[string]string{},
		Limit:             intQuery(c, "limit", 200),
		Offset:            intQuery(c, "offset", 0),
	}
	for _, id := range strings.Split(c.Query("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			q.IDs = append(q.IDs, id)
		}
	}
	for key, values := range c.Request.URL.Query() {
		if !strings.HasPrefix(key, "attr_") || len(values) == 0 {
			continue
		}
		name := strings.TrimPrefix(key, "attr_")
		if asset.AttrFilterAllowed(name) && strings.TrimSpace(values[0]) != "" {
			q.Attrs[name] = strings.TrimSpace(values[0])
		}
	}
	for _, raw := range strings.Split(c.Query("status_code"), ",") {
		if code, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && code >= 100 && code <= 599 {
			q.StatusCodes = append(q.StatusCodes, code)
		}
	}
	if raw := c.Query("auth_required"); raw != "" {
		v := raw == "1" || strings.EqualFold(raw, "true")
		q.AuthRequired = &v
	}
	// Resolve project_id: the frontend may pass a public seq number (e.g.
	// "1") or the full UUID (proj_xxx). The storage layer expects the UUID,
	// so resolve the seq form via the project service (dual addressing, same
	// as scans).
	if q.ProjectID != "" {
		if pid, err := r.svc.Projects.ResolveID(c.Request.Context(), q.ProjectID); err == nil && pid != "" {
			q.ProjectID = pid
		}
	}
	// Comma-separated types (e.g. type=url,webapp,service) — the project
	// detail tabs fetch one merged, paginated list per tab.
	if t := c.Query("type"); t != "" {
		for _, part := range strings.Split(t, ",") {
			if part = strings.TrimSpace(part); part != "" && asset.Type(part).Valid() {
				q.Types = append(q.Types, asset.Type(part))
			}
		}
	}
	// with_total=1: paginated envelope {items, total} for server-driven UI
	// paging; the default stays a bare array (existing consumers).
	if c.Query("with_total") == "1" {
		total, err := r.svc.Queries.CountAssets(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		assets, err := r.svc.Queries.ListAssets(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		if secretHidden(c) {
			assets = asset.MaskedAssets(assets)
		}
		if assets == nil {
			assets = []*asset.Asset{}
		}
		c.JSON(http.StatusOK, gin.H{"items": assets, "total": total, "offset": q.Offset, "limit": q.Limit})
		return
	}
	assets, err := r.svc.Queries.ListAssets(c.Request.Context(), q)
	if err == nil && secretHidden(c) {
		assets = asset.MaskedAssets(assets)
	}
	response(c, assets, err, http.StatusOK)
}

func (r *Router) assetTypeCounts(c *gin.Context) {
	pid := c.Query("project_id")
	if pid != "" {
		if resolved, err := r.svc.Projects.ResolveID(c.Request.Context(), pid); err == nil && resolved != "" {
			pid = resolved
		}
	}
	q := asset.AssetQuery{
		ProjectID:         pid,
		ScanID:            c.Query("scan_id"),
		Source:            c.Query("source"),
		IncludeSuppressed: c.Query("include_suppressed") == "1",
	}
	counts, err := r.svc.Queries.CountAssetsByTypeQuery(c.Request.Context(), q)
	response(c, counts, err, http.StatusOK)
}

func (r *Router) getAsset(c *gin.Context) {
	a, err := r.svc.Queries.GetAsset(c.Request.Context(), c.Param("id"))
	if err == nil && secretHidden(c) {
		a = asset.MaskedAsset(a)
	}
	response(c, a, err, http.StatusOK)
}

func (r *Router) getAssetGraph(c *gin.Context) {
	g, err := r.svc.Queries.GetAssetGraph(c.Request.Context(), c.Param("id"))
	if err == nil && g != nil && secretHidden(c) {
		ng := *g
		ng.Asset = asset.MaskedAsset(g.Asset)
		ng.Peers = asset.MaskedAssets(g.Peers)
		g = &ng
	}
	response(c, g, err, http.StatusOK)
}

// resolvePID resolves a project_id query parameter from a public seq number
// to the full UUID the storage layer expects. Returns "" when the param is
// empty or unresolvable (the query then runs unscoped).
func (r *Router) resolvePID(c *gin.Context) string {
	pid := c.Query("project_id")
	if pid == "" {
		return ""
	}
	if resolved, err := r.svc.Projects.ResolveID(c.Request.Context(), pid); err == nil && resolved != "" {
		return resolved
	}
	return pid
}

func (r *Router) listEndpoints(c *gin.Context) {
	q := model.EndpointQuery{
		ProjectID: r.resolvePID(c),
		Method:    c.Query("method"),
		Search:    c.Query("search"),
		Source:    c.Query("source"),
		Host:      c.Query("host"),
		Path:      c.Query("path"),
		Param:     c.Query("param"),
		Limit:     intQuery(c, "limit", 200),
		Offset:    intQuery(c, "offset", 0),
	}
	if sc := c.Query("status"); sc != "" {
		if n, err := strconv.Atoi(sc); err == nil {
			q.StatusCode = n
		}
	}
	if ar := c.Query("auth_required"); ar != "" {
		v := ar == "1" || ar == "true"
		q.AuthRequired = &v
	}
	if c.Query("with_total") == "1" {
		total, err := r.svc.Queries.CountEndpoints(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		endpoints, err := r.svc.Queries.ListEndpoints(c.Request.Context(), q)
		if err != nil {
			response(c, nil, err, http.StatusOK)
			return
		}
		if endpoints == nil {
			endpoints = []*model.Endpoint{}
		}
		c.JSON(http.StatusOK, gin.H{"items": endpoints, "total": total, "offset": q.Offset, "limit": q.Limit})
		return
	}
	endpoints, err := r.svc.Queries.ListEndpoints(c.Request.Context(), q)
	response(c, endpoints, err, http.StatusOK)
}

func (r *Router) getEndpoint(c *gin.Context) {
	e, err := r.svc.Queries.GetEndpoint(c.Request.Context(), c.Param("id"))
	response(c, e, err, http.StatusOK)
}

func (r *Router) listURLs(c *gin.Context) {
	urls, err := r.svc.Queries.ListURLs(c.Request.Context(), r.resolvePID(c), intQuery(c, "limit", 500))
	response(c, urls, err, http.StatusOK)
}

func (r *Router) listAPIs(c *gin.Context) {
	apis, err := r.svc.Queries.ListAPIs(c.Request.Context(), r.resolvePID(c), intQuery(c, "limit", 500))
	response(c, apis, err, http.StatusOK)
}

func (r *Router) webappAPIs(c *gin.Context) {
	apis, err := r.svc.Queries.WebAppAPIs(c.Request.Context(), r.resolvePID(c), c.Query("origin"), intQuery(c, "limit", 500))
	response(c, apis, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Profiles
// ---------------------------------------------------------------------------

func (r *Router) domainProfile(c *gin.Context) {
	p, err := r.svc.Profiles.DomainProfile(c.Request.Context(), r.resolvePID(c), c.Query("root"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

func (r *Router) ipProfile(c *gin.Context) {
	p, err := r.svc.Profiles.IPProfile(c.Request.Context(), r.resolvePID(c), c.Query("ip"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

func (r *Router) cidrProfile(c *gin.Context) {
	p, err := r.svc.Profiles.CIDRProfile(c.Request.Context(), r.resolvePID(c), c.Query("cidr"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

func (r *Router) webappProfile(c *gin.Context) {
	p, err := r.svc.Profiles.WebAppProfile(c.Request.Context(), r.resolvePID(c), c.Query("origin"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

func (r *Router) serviceProfile(c *gin.Context) {
	p, err := r.svc.Profiles.ServiceProfile(c.Request.Context(), r.resolvePID(c), c.Query("service"), intQuery(c, "limit", 500))
	response(c, p, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func bind(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return false
	}
	return true
}

func response(c *gin.Context, body any, err error, okStatus int) {
	if err != nil {
		mapError(c, err)
		return
	}
	if body == nil && okStatus == http.StatusNoContent {
		c.Status(http.StatusNoContent)
		return
	}
	c.JSON(okStatus, body)
}

func mapError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	case errors.Is(err, user.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
	case errors.Is(err, user.ErrMCPTokenNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "mcp token not found"})
	case errors.Is(err, model.ErrConflict), errors.Is(err, user.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": "conflict"})
	case errors.Is(err, model.ErrInvalidState):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, auth.ErrProtected):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case service.IsValidation(err), auth.IsBadRequest(err):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

// timeQuery parses an optional time parameter: an absolute RFC3339 timestamp
// or a relative duration (e.g. 24h, 7d). Nil when absent/invalid.
func timeQuery(c *gin.Context, name string) *time.Time {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t
	}
	if strings.HasSuffix(raw, "d") {
		if n, err := strconv.Atoi(strings.TrimSuffix(raw, "d")); err == nil && n > 0 {
			t := time.Now().Add(-time.Duration(n) * 24 * time.Hour)
			return &t
		}
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		t := time.Now().Add(-d)
		return &t
	}
	return nil
}

func intQuery(c *gin.Context, name string, def int) int {
	if v := c.Query(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func int64Query(c *gin.Context, name string, def int64) int64 {
	if v := c.Query(name); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return def
}
