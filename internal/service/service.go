// Package service implements the M4 service layer: ScanService (create /
// estimate / lifecycle / results), ProjectService, QueryService and
// ProfileService, sitting on the scanner core (planner + scheduler + store)
// and the asset stores. It is the single orchestration seam shared by REST
// and (M5) MCP — no entry point bypasses it (architecture §10.4).
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/enrich/cve"
	"github.com/xyuxu/xlens/internal/enrich/github"
	"github.com/xyuxu/xlens/internal/enrich/icp"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
)

// Services aggregates the M4/M5 services.
type Services struct {
	Projects *ProjectService
	Scans    *ScanService
	Queries  *QueryService
	Profiles *ProfileService
	// Intel aggregates the attack surface for agents (target cards, ranked
	// findings, high-value targets, structured endpoint search) — the
	// recon-intelligence query layer (架构重心转移: 扫描编排 → 情报消费).
	Intel *IntelService
	// Pipelines manages user-defined pipeline specs (ADR 0010). Nil when the
	// store does not implement model.PipelineStore (e.g. minimal test stores).
	Pipelines *PipelineService
	// Policies manages reusable project-owned scan policies.
	Policies  *PolicyService
	Dashboard *DashboardService
	// Schedules manages periodic scans (M11). Nil when unsupported.
	Schedules *ScheduleService
	// Batches groups independent per-target scans from a multi-target
	// submission. Nil when the store does not implement model.BatchStore.
	Batches *BatchService
	// Monitor computes per-schedule asset changes. Nil when unsupported.
	Monitor *MonitorService
	// Notifications manages outbound notification channels (M11). Wired by
	// main (needs the console URL); nil disables the feature.
	Notifications *NotificationService
	// Audit records security-relevant operations (批次 5). Nil when the
	// store does not implement audit.Store; its methods are nil-safe.
	Audit *AuditService
	// Proxies manages the platform outbound-proxy pool (console-configured,
	// DB-persisted). Nil when the store does not implement model.ProxyStore
	// (minimal test stores).
	Proxies *ProxyService
	// ProxyConfigured reports whether a platform DEFAULT outbound proxy is
	// set — resolved live (the pool is console-managed, changes apply
	// without a restart); surfaced through /api/v1/capabilities so the
	// console can present per-project proxy options sensibly.
	ProxyConfigured func() bool
	// SubfinderConfigured reports whether passive-source API credentials
	// are available (P1-A); without them subdomain coverage is weak.
	SubfinderConfigured bool
	// VulnConfigured reports whether nuclei templates are available (P0
	// fix). A bare `go build` embeds no template bundle; without an explicit
	// template_dirs or a user-template directory, vuln_scan silently returns
	// zero findings. When false, /capabilities and MCP surface it so the
	// console can disable the vuln strategy with guidance instead of
	// letting a scan succeed vacuously.
	VulnConfigured bool
	// VulnTemplateDirs are the resolved nuclei template directories that
	// VulnConfigured was derived from — surfaced via /capabilities so the
	// console can show WHERE templates were found (or where to drop them).
	VulnTemplateDirs []string
	// VulnTemplateRoot is the default on-disk template root (<data>/nuclei-
	// templates). The upload endpoint extracts into it and refreshes
	// VulnTemplateDirs/VulnConfigured in place (no restart required).
	// Fingerprints manages the custom fingerprint rule library (ARL 指纹管理).
	Fingerprints   *FingerprintService
	FalsePositives *FalsePositiveService
	CDNs           *CDNService
	Screenshots    *ScreenshotService
	// ICPLookup is the synchronous MIIT lookup client used by asset details
	// and MCP lookup_icp (nil = disabled).
	ICPLookup *icp.Client
	// ICP is the asynchronous task queue behind the console ICP page.
	ICP *ICPTaskService
	// GitHub / CVE are free OSINT search clients (code leak + NVD).
	GitHub *github.Client
	CVE    *cve.Client
	// IntelMonitors runs cron-scheduled GitHub/CVE monitors.
	IntelMonitors    *IntelMonitorService
	System           *SystemService
	RuntimeConfig    *RuntimeConfigService
	PoCs             *PoCStore
	VulnTemplateRoot string
}

// New wires all services. asn (optional) pre-resolves AS-prefixed targets
// into CIDR targets before planning (architecture §8.6).
func New(store emitStore, projects asset.ProjectStore, queries asset.QueryStore,
	pl *planner.Planner, sch *scheduler.Scheduler, asn capability.ASNResolver, log *slog.Logger) *Services {
	if log == nil {
		log = slog.Default()
	}
	scans := NewScanService(store, projects, queries, pl, sch, asn, log)
	querySvc := NewQueryService(queries, store)
	var pipelines *PipelineService
	if ps, ok := store.(model.PipelineStore); ok {
		pipelines = NewPipelineService(ps, projects, log)
		scans.WithPipelines(pipelines)
	}
	var policies *PolicyService
	if ps, ok := store.(model.PolicyStore); ok {
		policies = NewPolicyService(ps, projects)
		scans.WithPolicies(policies)
	}
	var schedules *ScheduleService
	if ss, ok := store.(model.ScheduleStore); ok {
		schedules = NewScheduleService(ss, projects, log).WithScans(scans)
	}
	var batches *BatchService
	if bs, ok := store.(model.BatchStore); ok {
		batches = NewBatchService(bs, scans)
	}
	var monitor *MonitorService
	if cs, ok := store.(model.ChangeStore); ok && schedules != nil {
		monitor = NewMonitorService(cs, store, scans, schedules)
	}
	var notify model.NotifyStore
	if ns, ok := store.(model.NotifyStore); ok {
		notify = ns
	}
	var auditSvc *AuditService
	if as, ok := store.(audit.Store); ok {
		auditSvc = NewAuditService(as, log)
	}
	var dashboard *DashboardService
	if ds, ok := store.(DashboardStore); ok {
		dashboard = NewDashboardService(ds)
	}
	var cdns *CDNService
	if cs, ok := store.(CDNStore); ok {
		cdns = NewCDNService(cs)
	}
	var falsePositives *FalsePositiveService
	if fps, ok := store.(model.FalsePositiveStore); ok {
		falsePositives = NewFalsePositiveService(fps, projects)
	}
	var runtimeConfig *RuntimeConfigService
	if ss, ok := store.(SettingsStore); ok {
		runtimeConfig = NewRuntimeConfigService(ss)
		scans.WithRuntimeConfig(runtimeConfig)
	}
	// Outbound-proxy pool (console-managed, DB-persisted): the ScanService
	// resolves each scan's proxy from the pool at scan-creation time — pool
	// changes apply to new scans without a restart — and the ProjectService
	// validates egress_policy.proxy_id references against it.
	var proxies *ProxyService
	if ps, ok := store.(model.ProxyStore); ok {
		var settings SettingsStore
		if ss, ok := store.(SettingsStore); ok {
			settings = ss
		}
		proxies = NewProxyService(ps, settings, projects, log).WithAudit(auditSvc)
		scans.WithProxies(proxies)
	}
	return &Services{
		Projects:        NewProjectService(projects).WithDeleteGuards(store, notify).WithAudit(auditSvc).WithProxies(proxies),
		Scans:           scans.WithAudit(auditSvc),
		Queries:         querySvc,
		Profiles:        NewProfileService(queries),
		Intel:           NewIntelService(querySvc),
		Pipelines:       pipelines,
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

// ---------------------------------------------------------------------------
// Project service
// ---------------------------------------------------------------------------

// ProjectService manages projects (scope + egress configuration).
type ProjectService struct {
	projects asset.ProjectStore
	// scans guards deletion (rejects while the project has active scans);
	// notify detaches the project's channels on delete. Both optional —
	// minimal test stores skip the guards.
	scans  model.ScanStore
	notify model.NotifyStore
	// audit records scope/egress/auth changes and deletions (批次 5);
	// nil-safe.
	audit *AuditService
	// proxies validates egress_policy.proxy_id references against the pool;
	// nil = format check only.
	proxies *ProxyService
}

// WithDeleteGuards wires the stores the delete path needs.
func (s *ProjectService) WithDeleteGuards(scans model.ScanStore, notify model.NotifyStore) *ProjectService {
	s.scans = scans
	s.notify = notify
	return s
}

// WithAudit wires the audit recorder for scope/egress/auth changes and
// deletions (批次 5).
func (s *ProjectService) WithAudit(a *AuditService) *ProjectService {
	s.audit = a
	return s
}

// WithProxies wires the proxy-pool service for egress_policy.proxy_id
// validation (nil = references are format-checked only).
func (s *ProjectService) WithProxies(p *ProxyService) *ProjectService {
	s.proxies = p
	return s
}

// NewProjectService builds a ProjectService.
func NewProjectService(p asset.ProjectStore) *ProjectService { return &ProjectService{projects: p} }

// CreateProjectRequest is the payload for project creation.
type CreateProjectRequest struct {
	Name         string         `json:"name"`
	Group        string         `json:"group,omitempty"`
	ScopeDomains []string       `json:"scope_domains"`
	ScopeCIDRs   []string       `json:"scope_cidrs"`
	EgressPolicy map[string]any `json:"egress_policy"`
	// Auth is the optional HTTP auth material (headers/cookies) applied to
	// web-facing scans of this project.
	Auth map[string]any `json:"auth,omitempty"`
}

// Create makes a new project.
func (s *ProjectService) Create(ctx context.Context, req CreateProjectRequest) (*asset.Project, error) {
	if req.Name == "" {
		return nil, errValidation("project name is required")
	}
	if _, err := merger.NewScope(req.ScopeDomains, req.ScopeCIDRs); err != nil {
		return nil, errValidation(err.Error())
	}
	if err := validateEgress(ctx, req.EgressPolicy, s.proxies); err != nil {
		return nil, err
	}
	p := &asset.Project{
		ID:           "proj_" + uuid.NewString(),
		Name:         req.Name,
		ScopeDomains: req.ScopeDomains,
		ScopeCIDRs:   req.ScopeCIDRs,
		EgressPolicy: req.EgressPolicy,
		CreatedAt:    time.Now().UTC(),
	}
	if auth, err := validateAuth(req.Auth); err != nil {
		return nil, err
	} else if auth != nil {
		p.Config = map[string]any{"auth": auth}
	}
	if group := strings.TrimSpace(req.Group); group != "" {
		if len(group) > 80 {
			return nil, errValidation("group name exceeds 80 characters")
		}
		if p.Config == nil {
			p.Config = map[string]any{}
		}
		p.Group = group
		p.Config["group"] = group
	}
	if err := s.projects.CreateProject(ctx, p); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionProjectCreated, "project", p.ID, p.Name)
	return p, nil
}

// resolveProjectRef accepts the full proj_<uuid> id or a plain integer seq
// (the public ID shown in the UI) and resolves the project. Unknown shapes
// fall through to the id lookup so ErrNotFound propagates.
func resolveProjectRef(ctx context.Context, projects asset.ProjectStore, idOrSeq string) (*asset.Project, error) {
	if seq, ok := refSeq(idOrSeq); ok {
		return projects.GetProjectBySeq(ctx, seq)
	}
	return projects.GetProject(ctx, idOrSeq)
}

// refSeq reports whether ref is a plain positive integer — the public seq
// addressing form ("1", "42").
func refSeq(ref string) (int, bool) {
	if ref == "" || len(ref) > 18 {
		return 0, false
	}
	for i := 0; i < len(ref); i++ {
		if ref[i] < '0' || ref[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(ref)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// Get returns a project by full id or seq.
func (s *ProjectService) Get(ctx context.Context, id string) (*asset.Project, error) {
	return resolveProjectRef(ctx, s.projects, id)
}

// ResolveID maps the public addressing form (plain seq "1" or the full id)
// onto the internal project id — for plumbing that filters by the raw id
// (asset queries, MCP filters). An empty ref resolves to the empty id.
func (s *ProjectService) ResolveID(ctx context.Context, idOrSeq string) (string, error) {
	if idOrSeq == "" {
		return "", nil
	}
	p, err := resolveProjectRef(ctx, s.projects, idOrSeq)
	if err != nil {
		return "", err
	}
	return p.ID, nil
}

// List returns all projects.
func (s *ProjectService) List(ctx context.Context) ([]*asset.Project, error) {
	return s.projects.ListProjects(ctx)
}

// egressSummary renders a compact, value-light summary of an egress change
// for the audit detail: booleans and list lengths only, no CIDR payloads.
func egressSummary(egress map[string]any) string {
	parts := make([]string, 0, len(egress))
	for _, k := range []string{"deny_private", "deny_metadata", "proxy_id"} {
		if v, ok := egress[k]; ok {
			parts = append(parts, fmt.Sprintf("%s=%v", k, v))
		}
	}
	for _, k := range []string{"allow_cidrs", "deny_cidrs"} {
		if list, ok := egress[k].([]any); ok {
			parts = append(parts, fmt.Sprintf("%s=%d", k, len(list)))
		}
	}
	return strings.Join(parts, " ")
}

// Delete removes a project and everything it owns — assets, edges,
// endpoints, scans and their records, schedules, policies (storage cascade).
// Notification channels bound to the project are detached (they become
// global) rather than destroyed, so no credentials are lost. Rejected with a
// 409 while any of the project's scans is still active: workers would write
// into deleted rows.
func (s *ProjectService) Delete(ctx context.Context, ref string) error {
	p, err := resolveProjectRef(ctx, s.projects, ref)
	if err != nil {
		return err
	}
	if s.scans != nil {
		active, err := s.scans.ListActiveScans(ctx)
		if err != nil {
			return err
		}
		for _, sc := range active {
			if sc.ProjectID == p.ID {
				return fmt.Errorf("%w: project has an active scan (seq %d, %s); cancel it first", model.ErrInvalidState, sc.Seq, sc.Pipeline)
			}
		}
	}
	if s.notify != nil {
		if err := s.notify.DetachChannelProject(ctx, p.ID); err != nil {
			return err
		}
	}
	if err := s.projects.DeleteProject(ctx, p.ID); err != nil {
		return err
	}
	s.audit.Record(ctx, audit.ActionProjectDeleted, "project", p.ID, p.Name)
	return nil
}

// UpdateScope replaces a project's scope.
func (s *ProjectService) UpdateScope(ctx context.Context, id string, domains, cidrs []string) (*asset.Project, error) {
	if _, err := merger.NewScope(domains, cidrs); err != nil {
		return nil, errValidation(err.Error())
	}
	p, err := resolveProjectRef(ctx, s.projects, id)
	if err != nil {
		return nil, err
	}
	if err := s.projects.UpdateProjectScope(ctx, p.ID, domains, cidrs); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionScopeUpdated, "project", p.ID,
		fmt.Sprintf("domains=%d cidrs=%d", len(domains), len(cidrs)))
	return s.projects.GetProject(ctx, p.ID)
}

// UpdateGroup moves a project to an ARL-style parent group. The value lives in
// the existing project config, so no schema or auth material changes are needed.
func (s *ProjectService) UpdateGroup(ctx context.Context, id, group string) (*asset.Project, error) {
	group = strings.TrimSpace(group)
	if len(group) > 80 {
		return nil, errValidation("group name exceeds 80 characters")
	}
	p, err := resolveProjectRef(ctx, s.projects, id)
	if err != nil {
		return nil, err
	}
	if p.Config == nil {
		p.Config = map[string]any{}
	}
	if group == "" {
		delete(p.Config, "group")
	} else {
		p.Config["group"] = group
	}
	if err := s.projects.UpdateProjectConfig(ctx, p.ID, p.Config); err != nil {
		return nil, err
	}
	p.Group = group
	s.audit.Record(ctx, "project_group_updated", "project", p.ID, group)
	return p, nil
}

// UpdateEgress replaces a project's egress policy (deny_private /
// deny_metadata / proxy_id / allow_cidrs / deny_cidrs).
func (s *ProjectService) UpdateEgress(ctx context.Context, id string, egress map[string]any) (*asset.Project, error) {
	if err := validateEgress(ctx, egress, s.proxies); err != nil {
		return nil, err
	}
	p, err := resolveProjectRef(ctx, s.projects, id)
	if err != nil {
		return nil, err
	}
	if err := s.projects.UpdateProjectEgress(ctx, p.ID, egress); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionEgressUpdated, "project", p.ID, egressSummary(egress))
	return s.projects.GetProject(ctx, p.ID)
}

// UpdateAuth replaces the project's HTTP auth material (headers + cookies)
// applied to web-facing scans (http_probe / crawl / vuln_scan). An empty or nil
// auth clears the block.
func (s *ProjectService) UpdateAuth(ctx context.Context, id string, auth map[string]any) (*asset.Project, error) {
	clean, err := validateAuth(auth)
	if err != nil {
		return nil, err
	}
	p, err := resolveProjectRef(ctx, s.projects, id)
	if err != nil {
		return nil, err
	}
	cfg := make(map[string]any, len(p.Config))
	for k, v := range p.Config {
		cfg[k] = v
	}
	if clean == nil {
		delete(cfg, "auth")
	} else {
		cfg["auth"] = clean
	}
	if err := s.projects.UpdateProjectConfig(ctx, p.ID, cfg); err != nil {
		return nil, err
	}
	detail := "cleared"
	if clean != nil {
		hdrs, _ := clean["headers"].(map[string]any)
		detail = fmt.Sprintf("headers=%d", len(hdrs))
	}
	s.audit.Record(ctx, audit.ActionAuthUpdated, "project", p.ID, detail)
	return s.projects.GetProject(ctx, p.ID)
}

// validateAuth checks the auth payload shape and returns a normalized copy:
// an optional `headers` object (string→string, keys trimmed, empties dropped)
// and an optional `cookies` string (a raw Cookie header value).
func validateAuth(auth map[string]any) (map[string]any, error) {
	if auth == nil {
		return nil, nil
	}
	out := map[string]any{}
	for k, v := range auth {
		switch k {
		case "headers":
			m, ok := v.(map[string]any)
			if !ok {
				return nil, errValidation("auth.headers must be an object of string values")
			}
			headers := map[string]any{}
			for hk, hv := range m {
				sv, ok := hv.(string)
				if !ok {
					return nil, errValidation("auth.headers." + strings.TrimSpace(hk) + " must be a string")
				}
				hk = strings.TrimSpace(hk)
				sv = strings.TrimSpace(sv)
				if hk == "" || sv == "" {
					continue
				}
				headers[hk] = sv
			}
			if len(headers) > 0 {
				out["headers"] = headers
			}
		case "cookies":
			sv, ok := v.(string)
			if !ok {
				return nil, errValidation("auth.cookies must be a string")
			}
			if sv = strings.TrimSpace(sv); sv != "" {
				out["cookies"] = sv
			}
		default:
			return nil, errValidation("auth: unknown key " + k)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// validateEgress checks the known keys, that CIDR lists parse, and that
// proxy_id references a real pool entry ("" = platform default, "direct" =
// explicit direct egress).
func validateEgress(ctx context.Context, egress map[string]any, proxies *ProxyService) error {
	if egress == nil {
		return nil
	}
	for k := range egress {
		switch k {
		case "deny_private", "deny_metadata":
			if _, ok := egress[k].(bool); !ok {
				return errValidation("egress." + k + " must be a boolean")
			}
		case "proxy_id":
			v, ok := egress[k].(string)
			if !ok {
				return errValidation("egress.proxy_id must be a string")
			}
			if err := ValidateProxyID(ctx, proxies, v); err != nil {
				return err
			}
		case "allow_cidrs", "deny_cidrs":
			for _, raw := range stringSliceOf(egress[k]) {
				if _, err := netip.ParsePrefix(raw); err != nil {
					return errValidation("egress." + k + ": invalid CIDR " + raw)
				}
			}
		default:
			return errValidation("egress: unknown key " + k)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

// ValidationError marks request-level validation failures (HTTP 400/422).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func errValidation(msg string) error { return &ValidationError{Msg: msg} }

// IsValidation reports whether err is a request validation error.
func IsValidation(err error) bool {
	var ve *ValidationError
	return errors.As(err, &ve)
}

// egressFromProject parses a project egress map into a merger policy; nil or
// unparseable maps fall back to the safe default.
func egressFromProject(m map[string]any) *merger.EgressPolicy {
	if m == nil {
		return merger.DefaultEgress()
	}
	e := merger.DefaultEgress()
	if v, ok := m["deny_private"].(bool); ok {
		e.DenyPrivate = v
	}
	if v, ok := m["deny_metadata"].(bool); ok {
		e.DenyMetadata = v
	}
	for _, raw := range stringSliceOf(m["allow_cidrs"]) {
		if p, err := netip.ParsePrefix(raw); err == nil {
			e.AllowCIDRs = append(e.AllowCIDRs, p.Masked())
		}
	}
	for _, raw := range stringSliceOf(m["deny_cidrs"]) {
		if p, err := netip.ParsePrefix(raw); err == nil {
			e.DenyCIDRs = append(e.DenyCIDRs, p.Masked())
		}
	}
	return e
}

func stringSliceOf(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return []string{t}
	}
	return nil
}

// emitStore is the persistence surface the emit factory needs: the scanner
// store plus the asset upserts the merger performs. Both storage.Store (PG)
// and storage/mem.Store satisfy it.
type emitStore interface {
	model.Store
	asset.Store
}

// NewEmitFactory builds the worker emit factory: per job it constructs a
// Finding Merger bound to the job's project/scan/stage, the project's scope
// and egress policy, the scan's scope enforcement mode, and bumps the shared
// stage findings counter on every ingested finding (the scheduler folds the
// counter into Stage.Findings).
func NewEmitFactory(store emitStore, projects asset.ProjectStore, findings *count.StageFindings, log *slog.Logger) worker.EmitFactory {
	if findings == nil {
		findings = count.NewStageFindings()
	}
	if log == nil {
		log = slog.Default()
	}
	return func(job *model.Job) (model.EmitFunc, error) {
		scan, err := store.GetScan(context.Background(), job.ScanID)
		if err != nil {
			return nil, err
		}
		proj, err := projects.GetProject(context.Background(), scan.ProjectID)
		if err != nil {
			return nil, err
		}
		scope, err := merger.NewScope(proj.ScopeDomains, proj.ScopeCIDRs)
		if err != nil {
			return nil, err
		}
		enforcement := ""
		if len(scan.Policy) > 0 {
			var pol struct {
				Target struct {
					ScopeEnforcement string `json:"scope_enforcement"`
				} `json:"target"`
			}
			if json.Unmarshal(scan.Policy, &pol) == nil {
				enforcement = pol.Target.ScopeEnforcement
			}
		}
		m := merger.New(store, merger.Config{
			ProjectID:   scan.ProjectID,
			ScanID:      job.ScanID,
			StageID:     job.StageID,
			Capability:  job.Capability,
			Scope:       scope,
			Enforcement: enforcement,
			Egress:      egressFromProject(proj.EgressPolicy),
		}, log)
		return func(ctx context.Context, f asset.Finding) error {
			ok, err := m.Process(ctx, f)
			if ok {
				findings.Inc(job.StageID)
				// Domain discovery event (ADR 0009): every ingested finding
				// is one row of the run's discovery timeline (SSE/event log).
				_, _ = store.AppendEvent(ctx, &model.ScanEvent{
					ScanID:    job.ScanID,
					Type:      scheduler.EvAssetDiscovered,
					Payload:   map[string]any{"asset_type": string(f.Type), "value": f.Value, "source": f.Source},
					CreatedAt: time.Now(),
				})
			}
			return err
		}, nil
	}
}
