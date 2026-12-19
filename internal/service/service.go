// Package service implements the M4 service layer: scan.ScanService (create /
// estimate / lifecycle / results), project.ProjectService, intel.QueryService and
// intel.ProfileService, sitting on the scanner core (planner + scheduler + store)
// and the asset stores. It is the single orchestration seam shared by REST
// and (M5) MCP — no entry point bypasses it (architecture §10.4).
package service

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/enrich/cve"
	"github.com/xyuxu/xlens/internal/enrich/github"
	"github.com/xyuxu/xlens/internal/enrich/icp"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/finding"
	"github.com/xyuxu/xlens/internal/service/intel"
	"github.com/xyuxu/xlens/internal/service/notify"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/pagewatch"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/service/realtime"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/sensitive"
)

// Services aggregates the M4/M5 services.
type Services struct {
	Projects *project.ProjectService
	Scans    *scan.ScanService
	Queries  *intel.QueryService
	Profiles *intel.ProfileService
	// Intel aggregates the attack surface for agents (target cards, ranked
	// findings, high-value targets, structured endpoint search) — the
	// recon-intelligence query layer (架构重心转移: 扫描编排 → 情报消费).
	Intel *intel.IntelService
	// Policies manages reusable project-owned scan policies.
	Policies  *rules.PolicyService
	Dashboard *intel.DashboardService
	// SensitiveRules manages the sensitive-detection rule catalog (custom
	// rule CRUD + per-project enable/disable overrides). Nil on stores
	// without the rule repo; the REST layer 501s then. Wired by main (the
	// assembly history lives with the storage repos).
	SensitiveRules *sensitive.RuleService
	// PageWatch manages page/JS watches and their observation history.
	// Nil on stores without the repo; the REST layer 501s then.
	PageWatch *pagewatch.Service
	// Findings owns the shared finding-triage and evidence-content domain:
	// manual verdicts for secret/vulnerability/takeover findings plus the
	// raw content-addressed evidence bodies (asset attrs.body_hash). Nil on
	// stores without the repo; the REST layer 501s then.
	Findings *finding.Service
	// PageWatchRunner is the watch scheduler: due watches fire as normal
	// page_watch scans through Scans (no second execution path). Wired by
	// main (needs Scans + PageWatch); nil disables automation.
	PageWatchRunner *pagewatch.Runner
	// Schedules manages periodic scans (M11). Nil when unsupported.
	Schedules *orchestration.ScheduleService
	// Batches groups independent per-target scans from a multi-target
	// submission. Nil when the store does not implement model.BatchStore.
	Batches *orchestration.BatchService
	// Monitor computes per-schedule asset changes. Nil when unsupported.
	Monitor *orchestration.MonitorService
	// Notifications manages outbound notification channels (M11). Wired by
	// main (needs the console URL); nil disables the feature.
	Notifications *notify.NotificationService
	// Audit records security-relevant operations (批次 5). Nil when the
	// store does not implement audit.Store; its methods are nil-safe.
	Audit *platform.AuditService
	// Proxies manages the platform outbound-proxy pool (console-configured,
	// DB-persisted). Nil when the store does not implement model.ProxyStore
	// (minimal test stores).
	Proxies *platform.ProxyService
	// ProxyConfigured reports whether a platform DEFAULT outbound proxy is
	// set — resolved live (the pool is console-managed, changes apply
	// without a restart); surfaced through /api/v1/capabilities so the
	// console can present per-project proxy options sensibly.
	ProxyConfigured func() bool
	// VulnConfigured reports whether nuclei templates are available (P0
	// fix). A bare `go build` embeds no template bundle; without an explicit
	// template_dirs or a user-template directory, vuln_scan silently returns
	// zero findings. When false, /capabilities and MCP surface it so the
	// console can disable the vuln strategy with guidance instead of
	// letting a scan succeed vacuously. main writes it once at startup;
	// afterwards it changes only through SetVulnConfigured (template
	// refreshes), because REST/MCP handlers read it concurrently.
	VulnConfigured bool
	// VulnTemplateDirs are the resolved nuclei template directories that
	// VulnConfigured was derived from — surfaced via /capabilities so the
	// console can show WHERE templates were found (or where to drop them).
	// Same synchronization contract as VulnConfigured: after startup, reads
	// go through VulnRuntime and mutations through EnsureVulnTemplateDir.
	VulnTemplateDirs []string
	// VulnTemplateRoot is the default on-disk template root
	// (<data>/nuclei). The upload endpoint extracts into it and
	// refreshes VulnTemplateDirs/VulnConfigured in place (no restart
	// required). It is written once at startup and never mutated, so
	// unsynchronized reads are safe.
	VulnTemplateRoot string

	// vulnMu guards the mutable nuclei-template runtime state above: the
	// upload/sync endpoints refresh it while REST and MCP handlers read it.
	vulnMu sync.RWMutex

	// Fingerprints manages the custom fingerprint rule library (ARL 指纹管理).
	Fingerprints *rules.FingerprintService
	// Dictionaries manages the fixed three dictionaries' PostgreSQL entries
	// (seed/append/delete/import/reset) and serves the scanner wordlist read
	// path. Wired by main (needs the dictionary repo); the REST layer 501s
	// when nil.
	Dictionaries   *rules.DictionaryService
	FalsePositives *rules.FalsePositiveService
	CDNs           *rules.CDNService
	Screenshots    *scan.ScreenshotService
	// ICPLookup is the synchronous MIIT lookup client used by asset details
	// and MCP lookup_icp (nil = disabled).
	ICPLookup *icp.Client
	// ICP is the asynchronous task queue behind the console ICP page.
	ICP *platform.ICPTaskService
	// GitHub / CVE are free OSINT search clients (code leak + NVD).
	GitHub *github.Client
	CVE    *cve.Client
	// IntelMonitors runs cron-scheduled GitHub/CVE monitors.
	IntelMonitors *platform.IntelMonitorService
	// Enrichment manages console-configured GitHub/CVE credentials.
	Enrichment    *platform.EnrichmentService
	System        *platform.SystemService
	RuntimeConfig *platform.RuntimeConfigService
	// Realtime is the in-process SSE subscription hub/reconciler. Nil on
	// minimal test stores; stream handlers answer 501 when nil.
	Realtime *realtime.Hub
}

// VulnRuntime returns the current nuclei-template runtime state: whether
// active templates exist and the resolved template directories. The dirs
// slice is a private copy — callers never alias the shared state.
func (s *Services) VulnRuntime() (bool, []string) {
	s.vulnMu.RLock()
	defer s.vulnMu.RUnlock()
	return s.VulnConfigured, append([]string(nil), s.VulnTemplateDirs...)
}

// SetVulnConfigured reports whether active nuclei templates exist after a
// managed refresh (upload/sync/enable disable).
func (s *Services) SetVulnConfigured(configured bool) {
	s.vulnMu.Lock()
	s.VulnConfigured = configured
	s.vulnMu.Unlock()
}

// EnsureVulnTemplateDir adds dir to the runtime template directories when
// it is not already present (paths compared cleaned, so the managed root is
// never appended twice). The copy-on-write replacement is both the
// duplicate-root guard and the check-then-append race guard; it also keeps
// a startup caller's backing array from being mutated in place.
func (s *Services) EnsureVulnTemplateDir(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	cleaned := filepath.Clean(dir)
	s.vulnMu.Lock()
	defer s.vulnMu.Unlock()
	for _, existing := range s.VulnTemplateDirs {
		if filepath.Clean(existing) == cleaned {
			return
		}
	}
	dirs := make([]string, 0, len(s.VulnTemplateDirs)+1)
	dirs = append(dirs, s.VulnTemplateDirs...)
	dirs = append(dirs, dir)
	s.VulnTemplateDirs = dirs
}

// New wires all services. asn (optional) pre-resolves AS-prefixed targets
// into CIDR targets before planning (architecture §8.6).
func New(store contract.EmitStore, projects asset.ProjectStore, queries asset.QueryStore,
	pl *planner.Planner, sch *scheduler.Scheduler, asn capability.ASNResolver, log *slog.Logger) *Services {
	if log == nil {
		log = slog.Default()
	}
	scans := scan.NewScanService(store, projects, queries, pl, sch, asn, log)
	querySvc := intel.NewQueryService(queries, store)
	var policies *rules.PolicyService
	if ps, ok := store.(model.PolicyStore); ok {
		policies = rules.NewPolicyService(ps, projects)
		scans.WithPolicies(policies)
	}
	var schedules *orchestration.ScheduleService
	if ss, ok := store.(model.ScheduleStore); ok {
		schedules = orchestration.NewScheduleService(ss, projects, log).WithScans(scans)
	}
	var batches *orchestration.BatchService
	if bs, ok := store.(model.BatchStore); ok {
		batches = orchestration.NewBatchService(bs, scans)
	}
	var monitor *orchestration.MonitorService
	if cs, ok := store.(model.ChangeStore); ok && schedules != nil {
		monitor = orchestration.NewMonitorService(cs, store, scans, schedules)
	}
	var notify model.NotifyStore
	if ns, ok := store.(model.NotifyStore); ok {
		notify = ns
	}
	var auditSvc *platform.AuditService
	if as, ok := store.(audit.Store); ok {
		auditSvc = platform.NewAuditService(as, log)
	}
	var dashboard *intel.DashboardService
	if ds, ok := store.(intel.DashboardStore); ok {
		dashboard = intel.NewDashboardService(ds)
	}
	var cdns *rules.CDNService
	if cs, ok := store.(rules.CDNStore); ok {
		cdns = rules.NewCDNService(cs)
	}
	var falsePositives *rules.FalsePositiveService
	if fps, ok := store.(model.FalsePositiveStore); ok {
		falsePositives = rules.NewFalsePositiveService(fps, projects)
	}
	var runtimeConfig *platform.RuntimeConfigService
	if ss, ok := store.(contract.SettingsStore); ok {
		runtimeConfig = platform.NewRuntimeConfigService(ss)
		scans.WithRuntimeConfig(runtimeConfig)
	}
	// Outbound-proxy pool (console-managed, DB-persisted): the scan.ScanService
	// resolves each scan's proxy from the pool at scan-creation time — pool
	// changes apply to new scans without a restart — and the project.ProjectService
	// validates egress_policy.proxy_id references against it.
	var proxies *platform.ProxyService
	if ps, ok := store.(model.ProxyStore); ok {
		var settings contract.SettingsStore
		if ss, ok := store.(contract.SettingsStore); ok {
			settings = ss
		}
		proxies = platform.NewProxyService(ps, settings, projects, log).WithAudit(auditSvc)
		scans.WithProxies(proxies)
	}
	projectSvc := project.NewProjectService(projects).WithDeleteGuards(store, notify).WithAudit(auditSvc).WithProxies(proxies)
	return &Services{
		Projects:        projectSvc,
		Scans:           scans.WithAudit(auditSvc),
		Queries:         querySvc,
		Profiles:        intel.NewProfileService(queries),
		Intel:           intel.NewIntelService(querySvc),
		Policies:        policies,
		Dashboard:       dashboard,
		Schedules:       schedules,
		Batches:         batches,
		Monitor:         monitor,
		Proxies:         proxies,
		ProxyConfigured: func() bool { return proxies != nil && proxies.DefaultConfigured(context.Background()) },
		Audit:           auditSvc,
		FalsePositives:  falsePositives,
		CDNs:            cdns,
		RuntimeConfig:   runtimeConfig,
	}
}
