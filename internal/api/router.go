// Package api exposes the M4 REST surface (/api/v1): projects, targets
// (parse preview), policies, pipelines, scans (create/estimate/lifecycle/
// results/events/report), assets, endpoints, profiles and auth. It is
// a thin transport over the service layer; no business logic lives here.
package api

import (
	"context"

	"github.com/gin-gonic/gin"

	xlai "github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/auth"
	xlmcp "github.com/xyuxu/xlens/internal/mcp"
	"github.com/xyuxu/xlens/internal/service"
)

type backgroundRunner interface {
	Go(name string, fn func(context.Context)) bool
}

type Router struct {
	svc        *service.Services
	ai         *xlai.Service
	targetJS   *service.TargetJSAnalyzer
	authSvc    *auth.Service
	mcpTokens  *auth.MCPTokenService
	mcpPolicy  *xlmcp.Policy
	background backgroundRunner
}

func New(svc *service.Services, authSvc *auth.Service) *Router {
	return &Router{svc: svc, authSvc: authSvc}
}

func (r *Router) WithBackground(background backgroundRunner) *Router {
	r.background = background
	return r
}

func (r *Router) goBackground(name string, fn func(context.Context)) {
	if r.background != nil {
		r.background.Go(name, fn)
		return
	}
	go fn(context.Background())
}

func (r *Router) WithAI(svc *xlai.Service) *Router {
	r.ai = svc
	return r
}

// WithTargetJS installs the on-demand AI JS->API analyzer used by
// POST /ai/js/target (asset drawer "AI API discovery" button, MCP).
func (r *Router) WithTargetJS(t *service.TargetJSAnalyzer) *Router {
	r.targetJS = t
	return r
}

func (r *Router) WithMCPTokens(m *auth.MCPTokenService) *Router {
	r.mcpTokens = m
	return r
}

func (r *Router) WithMCPPolicy(p *xlmcp.Policy) *Router {
	r.mcpPolicy = p
	return r
}

const principalKey = "xlens.principal"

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
	api.GET("/policies/presets", r.listPolicyPresets)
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
	api.GET("/ai/endpoint-candidates", r.listAIEndpointCandidates)
	api.POST("/ai/js/target", r.createAITargetJS)
	api.POST("/ai/chat", r.createAIChat)
	api.GET("/ai/chat/messages", r.listAIChatMessages)
	api.DELETE("/ai/chat/messages", r.clearAIChatMessages)
	api.POST("/ai/runs/:id/cancel", r.cancelAIRun)
	api.GET("/ai/actions", r.listAIActions)
	api.GET("/ai/actions/:id", r.getAIAction)
	api.POST("/ai/actions/:id/approve", r.approveAIAction)
	api.POST("/ai/actions/:id/reject", r.rejectAIAction)
	api.POST("/ai/actions/:id/stop", r.stopAIAction)
	api.GET("/ai/config", r.getAIConfig)
	api.PUT("/ai/config", r.updateAIConfig)
	api.POST("/ai/config/test", r.testAIConfig)
	api.POST("/ai/models", r.discoverAIModels)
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
	// 规则库（ARL 对齐）: Nuclei 模板检索/源码/统计 + 文本字典预览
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
	api.GET("/rules/nuclei/sync", r.getNucleiSyncStatus)
	api.POST("/rules/nuclei/dry-run", r.dryRunNucleiTemplate)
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

	// User management: system_admin only (ADR 0007 §6); agent identities
	// (MCP tokens) deliberately cannot manage accounts.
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
	userAdmin.POST("/audit-logs/delete", r.deleteAuditLogs)
	// Outbound-proxy pool management (console-configured; no yaml): writes
	// are system_admin-only like the rest of the admin surface.
	userAdmin.POST("/proxies", r.createProxy)
	userAdmin.PUT("/proxies/:id", r.updateProxy)
	userAdmin.DELETE("/proxies/:id", r.deleteProxy)
	userAdmin.PUT("/settings/proxy-default", r.setDefaultProxy)
	userAdmin.GET("/settings/scan", r.getScanRuntimeConfig)
	userAdmin.PUT("/settings/scan", r.updateScanRuntimeConfig)
	userAdmin.GET("/settings/enrich", r.getEnrichmentSettings)
	userAdmin.PUT("/settings/enrich", r.updateEnrichmentSettings)
	// 全局 CDN 识别规则（CIDR + CNAME 后缀）。
	userAdmin.GET("/rules/cdns", r.listCDNRules)
	userAdmin.POST("/rules/cdns", r.createCDNRule)
	userAdmin.POST("/rules/cdns/delete", r.deleteCDNRules)
	userAdmin.POST("/rules/cdns/test", r.testCDNRule)
	userAdmin.GET("/rules/cdns/:id", r.getCDNRule)
	userAdmin.PUT("/rules/cdns/:id", r.updateCDNRule)
	userAdmin.DELETE("/rules/cdns/:id", r.deleteCDNRule)
}
