// Package api exposes the M4 REST surface (/api/v1): projects, targets
// (parse preview), policies, pipelines, scans (create/estimate/lifecycle/
// results/events/report), assets, endpoints, profiles and auth. It is
// a thin transport over the service layer; no business logic lives here.
package api

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/auth"
	xlmcp "github.com/xyuxu/xlens/internal/mcp"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/platform"
)

type backgroundRunner interface {
	Go(name string, fn func(context.Context)) bool
}

type Router struct {
	svc        *service.Services
	authSvc    *auth.Service
	mcpTokens  *auth.MCPTokenService
	mcpPolicy  *xlmcp.Policy
	background backgroundRunner
	// workerSettings (optional) hot-resizes the worker pool's per-capability
	// slot counts (/settings/workers, system_admin only). Nil → 501.
	workerSettings *platform.WorkerSettingsService
	// httpAuth is the runtime HTTP Basic gate. The middleware is installed by
	// main; the admin endpoints read/write the same instance.
	httpAuth *HTTPAuthGate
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

func (r *Router) WithMCPTokens(m *auth.MCPTokenService) *Router {
	r.mcpTokens = m
	return r
}

func (r *Router) WithMCPPolicy(p *xlmcp.Policy) *Router {
	r.mcpPolicy = p
	return r
}

// WithWorkerSettings installs the worker slot hot-resize service
// (/settings/workers). The surface is system_admin-only at route level;
// nil keeps the endpoints an explicit 501.
func (r *Router) WithWorkerSettings(s *platform.WorkerSettingsService) *Router {
	r.workerSettings = s
	return r
}

// WithHTTPAuth installs the runtime HTTP Basic gate used by both middleware
// and the system_admin settings endpoints.
func (r *Router) WithHTTPAuth(g *HTTPAuthGate) *Router {
	r.httpAuth = g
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

	api := e.Group("/api/v1")
	api.Use(r.auth())
	// Projects.
	api.POST("/projects", r.createProject)
	api.GET("/projects", r.listProjects)
	api.GET("/projects/scan-counts", r.projectScanCounts)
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
	api.GET("/events/stream", r.eventsStream)
	api.GET("/system/health", r.systemHealth)
	api.GET("/system/version", r.systemVersion)
	// Outbound-proxy pool: reads are open to every authenticated principal
	// (project creation/scan views need the choices); writes are admin-only
	// below.
	api.GET("/proxies", r.listProxies)
	api.GET("/proxies/:id", r.getProxy)
	api.GET("/settings/proxy-default", r.getDefaultProxy)
	// Converter registry (metadata). Custom pipelines (ADR 0010) were removed
	// with the mutable-DAG executor: scans only run built-in templates or
	// fixed discovery recipes.
	api.GET("/converters", r.listConverters)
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
	api.GET("/scans/status-counts", r.scanStatusCounts)
	api.GET("/scans/:id", r.getScan)
	api.GET("/scans/:id/summary", r.scanSummary)
	api.GET("/scans/:id/targets", r.scanTargets)
	api.POST("/scans/:id/pause", r.pauseScan)
	api.POST("/scans/:id/resume", r.resumeScan)
	api.POST("/scans/:id/cancel", r.cancelScan)
	api.POST("/scans/:id/retry", r.retryScan)
	api.POST("/scans/:id/restart", r.restartScan)
	api.DELETE("/scans/:id", r.deleteScan)
	api.GET("/scans/:id/results", r.scanResults)
	api.GET("/scans/:id/diff", r.scanDiff)
	api.GET("/scans/:id/report", r.scanReport)
	api.GET("/scans/:id/events", r.scanEvents)
	api.GET("/scans/:id/events/window", r.scanEventsWindow)
	api.GET("/scans/:id/observations", r.scanObservations)
	api.GET("/scans/:id/stream", r.scanStream)
	// Batches: multi-target submissions fan out into independent scans so a
	// noisy target cannot block its siblings.
	api.POST("/batches", r.createBatch)
	api.GET("/batches", r.listBatches)
	api.GET("/batches/:id", r.getBatch)
	api.GET("/batches/:id/results", r.batchResults)
	api.POST("/batches/:id/stop", r.stopBatch)
	// Sensitive detection rules (viewer-readable catalog; project writes are
	// admin, global writes are system_admin, gated in the handlers). The
	// scope selector is project_id itself: absent/empty = global catalog,
	// which also switches the privilege gate inside the handlers.
	api.GET("/sensitive/rules", r.listSensitiveRules)
	api.GET("/sensitive/rules/:ref", r.getSensitiveRule)
	api.POST("/sensitive/rules", r.createSensitiveRule)
	api.PUT("/sensitive/rules/:ref", r.updateSensitiveRule)
	api.POST("/sensitive/rules/:ref/enable", r.toggleSensitiveRule)
	api.POST("/sensitive/rules/:ref/disable", r.disableSensitiveRule)
	api.DELETE("/sensitive/rules/:ref", r.deleteSensitiveRule)
	// Page watches (body/diff reads are admin-only in the handlers).
	api.GET("/page-watches", r.listPageWatches)
	api.POST("/page-watches", r.createPageWatch)
	api.GET("/page-watches/:id", r.getPageWatch)
	api.PUT("/page-watches/:id", r.updatePageWatch)
	api.DELETE("/page-watches/:id", r.deletePageWatch)
	api.POST("/page-watches/:id/enable", r.enablePageWatch)
	api.POST("/page-watches/:id/disable", r.disablePageWatch)
	api.GET("/page-watches/:id/observations", r.listWatchObservations)
	api.GET("/page-watches/:id/observations/latest/content", r.getWatchLatestContent)
	api.GET("/page-watches/:id/observations/:obs/content", r.getWatchObservationContent)
	api.GET("/page-watches/:id/diff", r.watchDiff)
	// Shared finding triage (viewer reads, admin writes).
	api.GET("/assets/triage", r.listAssetTriage)
	api.GET("/assets/triage/:id", r.getAssetTriage)
	api.PUT("/assets/triage/:id", r.setAssetTriage)
	// Assets / endpoints.
	api.GET("/assets/counts", r.assetTypeCounts)
	api.GET("/assets", r.listAssets)
	// Bounded, streamed asset download (CSV/JSON/XLSX). Registered before
	// /assets/:id so the literal wins; viewers may export (read), the
	// plaintext-secret privilege inside is system_admin-only.
	api.GET("/assets/export", r.exportAssets)
	api.GET("/assets/:id", r.getAsset)
	api.GET("/assets/:id/graph", r.getAssetGraph)
	// Raw evidence body addressed by the asset's attrs.body_hash (viewer
	// refused; download mode is always an attachment).
	api.GET("/assets/:id/content", r.getAssetContent)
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
	// 字典（固定三类，PostgreSQL 词条制）：词条级增删与重置为种子，
	// 与现有 rules 写接口同权限（认证用户可管理，无兼容别名）。
	api.GET("/rules/dictionaries", r.listDictionaries)
	api.GET("/rules/dictionaries/entries", r.listDictionaryEntries)
	api.POST("/rules/dictionaries/entries", r.appendDictionaryEntries)
	api.DELETE("/rules/dictionaries/entries", r.deleteDictionaryEntries)
	api.POST("/rules/dictionaries/import", r.importDictionary)
	api.GET("/rules/dictionaries/export", r.exportDictionary)
	api.POST("/rules/dictionaries/reset", r.resetDictionary)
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
	userAdmin.GET("/settings/http-auth", r.getHTTPAuthSettings)
	userAdmin.PUT("/settings/http-auth", r.updateHTTPAuthSettings)
	// Worker slot hot-resize: effective slot plan + full replacement. Same
	// system_admin gate as the rest of the admin settings surface; nil
	// service keeps the endpoints a 501.
	userAdmin.GET("/settings/workers", r.getWorkerSettings)
	userAdmin.PUT("/settings/workers", r.updateWorkerSettings)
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
