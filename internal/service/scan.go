package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/discovery"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/target"
)

// ScanService creates and drives scans through the planner + scheduler. All
// entry points funnel through here — there is no bypass path around the
// scanner core (architecture §11).
type ScanService struct {
	store    emitStore
	projects asset.ProjectStore
	queries  asset.QueryStore
	planner  *planner.Planner
	sch      *scheduler.Scheduler
	// asn (optional) pre-resolves AS-number targets into CIDR targets before
	// planning, so the expansion estimate/confirmation flow covers them
	// (architecture §8.6).
	asn capability.ASNResolver
	// proxies (optional) resolves the outbound proxy for a scan from the
	// project's egress_policy.proxy_id and the platform default pool entry
	// (ADR 0008 successor: the pool is DB-managed, console-configurable).
	// Resolved at scan-creation time — pool changes apply to new scans
	// without a restart; nil = direct egress (minimal test setups).
	proxies *ProxyService
	// now is the clock (M11d report timestamps); overridable for tests.
	now func() time.Time
	// pipelines (optional) resolves user-defined pipelines (ADR 0010) when
	// Pipeline names one instead of a built-in template.
	pipelines *PipelineService
	// policies resolves preset=custom:<id-or-name> into a stored policy layer.
	policies *PolicyService
	runtime  *RuntimeConfigService
	// audit records scan deletions (批次 5); nil-safe.
	audit *AuditService
	log   *slog.Logger
}

// NewScanService builds a ScanService. The outbound proxy comes from the
// proxy pool via WithProxies (absent = direct egress).
func NewScanService(store emitStore, projects asset.ProjectStore, queries asset.QueryStore,
	pl *planner.Planner, sch *scheduler.Scheduler, asn capability.ASNResolver, log *slog.Logger) *ScanService {
	return &ScanService{store: store, projects: projects, queries: queries, planner: pl, sch: sch, asn: asn, log: log, now: time.Now}
}

// WithClock overrides the clock (report timestamps; tests).
func (s *ScanService) WithClock(now func() time.Time) *ScanService { s.now = now; return s }

// WithPipelines attaches the pipeline service (ADR 0010 custom pipelines).
func (s *ScanService) WithPipelines(p *PipelineService) *ScanService { s.pipelines = p; return s }

// WithPolicies attaches reusable project policies (preset=custom:<ref>).
func (s *ScanService) WithPolicies(p *PolicyService) *ScanService { s.policies = p; return s }

func (s *ScanService) WithRuntimeConfig(r *RuntimeConfigService) *ScanService {
	s.runtime = r
	return s
}

// WithAudit wires the audit recorder for scan deletions (批次 5).
func (s *ScanService) WithAudit(a *AuditService) *ScanService { s.audit = a; return s }

// CreateScanRequest is the payload for scan creation. Either Pipeline (a
// built-in template) or Strategy (a discovery strategy, ADR 0009) selects the
// stage set; a strategy run is a discovery run — its feedback budgets drive
// event-driven graph expansion.
type CreateScanRequest struct {
	ProjectID string   `json:"project_id"`
	Name      string   `json:"name"`
	Targets   []string `json:"targets"`
	// BatchID groups independent per-target scans created from one
	// multi-target submission (server-side; normally set by BatchService).
	BatchID string `json:"batch_id,omitempty"`
	// ScheduleID links a scheduled/monitor scan to its schedule.
	ScheduleID string `json:"schedule_id,omitempty"`
	// AssetIDs / AssetQuery turn an existing result set into an immutable
	// target snapshot. They are the ARL risk-cruising workflow; normal target
	// parsing, scope enforcement and policy snapshots still apply.
	AssetIDs   []string          `json:"asset_ids,omitempty"`
	AssetQuery *asset.AssetQuery `json:"asset_query,omitempty"`
	Preset     string            `json:"preset"`
	Pipeline   string            `json:"pipeline"`
	// Strategy is a discovery strategy name (subdomain|web|network|full|tls).
	// Takes precedence over Pipeline when set.
	Strategy string `json:"strategy,omitempty"`
	// Params are the strategy controls (strict decode: unknown fields are
	// rejected): max_rounds (feedback depth) and max_jobs_per_stage.
	Params json.RawMessage `json:"params,omitempty"`
	// Override is the raw policy override JSON; decoded strictly (unknown
	// fields are rejected) so a typo cannot silently run the wrong options
	// (audit P1-4).
	Override json.RawMessage `json:"override,omitempty"`
	Confirm  bool            `json:"confirm"`
}

// CreateScanResult is the outcome of scan creation: either a created scan or,
// when the expansion estimate exceeds the budget, a confirmation requirement.
type CreateScanResult struct {
	Scan                 *model.Scan                `json:"scan,omitempty"`
	Estimate             *planner.ExpansionEstimate `json:"estimate,omitempty"`
	RequiresConfirmation bool                       `json:"requires_confirmation"`
	Skipped              []target.Skipped           `json:"skipped,omitempty"`
}

// ErrConfirmationRequired is returned (wrapped in the result) when an
// expansion estimate exceeds the budget and confirm was not set.
var ErrConfirmationRequired = errors.New("expansion estimate exceeds budget: confirmation required")

// ParsePreview is the target parse + normalization preview (no persistence).
type ParsePreview struct {
	Targets []*model.Target  `json:"targets"`
	Skipped []target.Skipped `json:"skipped,omitempty"`
	ByType  map[string]int   `json:"by_type"`
	Count   int              `json:"count"`
}

// ParseTargets normalizes a raw target list for preview (UI estimate flow).
func (s *ScanService) ParseTargets(raw []string) *ParsePreview {
	targets, skipped := target.Parse(raw)
	byType := map[string]int{}
	for _, t := range targets {
		byType[string(t.Type)]++
	}
	return &ParsePreview{Targets: targets, Skipped: skipped, ByType: byType, Count: len(targets)}
}

// Estimate previews a scan: parse + validate targets and compute the
// expansion estimate without creating anything. The result mirrors
// RequiresConfirmation so callers know whether create_scan will need
// confirm=true.
func (s *ScanService) Estimate(ctx context.Context, req CreateScanRequest) (*CreateScanResult, error) {
	plan, skipped, err := s.plan(ctx, req)
	if err != nil {
		return nil, err
	}
	return &CreateScanResult{
		Skipped:              skipped,
		Estimate:             plan.Estimate,
		RequiresConfirmation: plan.RequiresConfirmation,
	}, nil
}

// Create parses, validates, plans and persists a scan, then wakes the
// scheduler. Entry-level scope enforcement: every target must be inside the
// project scope (if any) before a scan is created.
func (s *ScanService) Create(ctx context.Context, req CreateScanRequest) (*CreateScanResult, error) {
	plan, skipped, err := s.plan(ctx, req)
	if err != nil {
		return nil, err
	}
	if plan.RequiresConfirmation && !req.Confirm {
		return &CreateScanResult{
			Estimate:             plan.Estimate,
			RequiresConfirmation: true,
			Skipped:              skipped,
		}, ErrConfirmationRequired
	}
	if err := s.store.CreateTargetSet(ctx, plan.TargetSet, plan.Targets); err != nil {
		return nil, err
	}
	if err := s.store.CreateScan(ctx, plan.Scan); err != nil {
		return nil, err
	}
	for _, st := range plan.Stages {
		if err := s.store.CreateStage(ctx, st); err != nil {
			return nil, err
		}
	}
	if err := s.sch.WakeScan(ctx, plan.Scan.ID); err != nil {
		s.log.Warn("wake scan", "scan", plan.Scan.ID, "err", err)
	}
	// Auth preflight (批次 A4): an authenticated scan whose session expired
	// fails silently — every web result quietly 401s away while the scan
	// completes green. One best-effort probe with the auth material makes
	// the condition visible as an auth_invalid scan event. Fire-and-forget:
	// never blocks or fails scan creation.
	if auth := planAuth(plan); !auth.Empty() {
		if t := firstWebTarget(plan.Targets); t != "" {
			go preflightAuth(context.WithoutCancel(ctx), s.store, plan.Scan.ID, t, auth, s.log)
		}
	}
	s.audit.Record(ctx, audit.ActionScanCreated, "scan", plan.Scan.ID,
		fmt.Sprintf("pipeline=%s targets=%d", plan.Scan.Pipeline, len(plan.Targets)))
	return &CreateScanResult{Scan: plan.Scan, Estimate: plan.Estimate, Skipped: skipped}, nil
}

// planAuth extracts the effective auth material from the planned scan's
// policy snapshot (project auth + per-scan override already merged by the
// planner).
func planAuth(plan *planner.Plan) policy.AuthOptions {
	var p policy.ScanPolicy
	if err := json.Unmarshal(plan.Scan.Policy, &p); err != nil {
		return policy.AuthOptions{}
	}
	return p.Auth
}

// firstWebTarget picks the first domain-ish target for the auth preflight
// probe (URL targets are used as-is).
func firstWebTarget(targets []*model.Target) string {
	for _, t := range targets {
		switch t.Type {
		case model.TargetURL:
			return strings.TrimSuffix(t.Value, "/")
		case model.TargetDomain, model.TargetSubdomain:
			return t.Value
		}
	}
	return ""
}

// plan runs the shared pre-scan pipeline: project lookup, target parsing and
// entry-level scope enforcement, then planner.Plan.
func (s *ScanService) plan(ctx context.Context, req CreateScanRequest) (*planner.Plan, []target.Skipped, error) {
	if req.ProjectID == "" {
		return nil, nil, errValidation("project_id is required")
	}
	proj, err := resolveProjectRef(ctx, s.projects, req.ProjectID)
	if err != nil {
		return nil, nil, err
	}
	req.ProjectID = proj.ID // the plan stores the resolved full id
	origin := "inline"
	if req.Pipeline == "" && req.Strategy == "" {
		req.Pipeline = "dns"
	}
	if req.Strategy != "" {
		req.Pipeline = "" // the strategy template replaces the pipeline
		origin = "discovery"
	}
	var runtimeCfg RuntimeConfig
	if s.runtime != nil {
		cfg, err := s.runtime.Config(ctx)
		if err != nil {
			return nil, nil, err
		}
		runtimeCfg = cfg
	}
	if req.Preset == "" {
		req.Preset = runtimeCfg.DefaultPreset
	}
	if req.Preset == "" {
		req.Preset = "normal"
	}
	policyDefault := runtimeCfg.policyDefault()
	if strings.HasPrefix(req.Preset, "custom:") {
		if s.policies == nil {
			return nil, nil, errValidation("custom policies are not configured")
		}
		ref := strings.TrimSpace(strings.TrimPrefix(req.Preset, "custom:"))
		preset, stored, err := s.policies.ScanDefault(ctx, proj.ID, ref)
		if err != nil {
			return nil, nil, err
		}
		req.Preset, policyDefault = preset, stored
	}
	assetTargets, assetSkipped, selected, err := s.resolveAssetTargets(ctx, proj.ID, req.AssetIDs, req.AssetQuery)
	if err != nil {
		return nil, nil, err
	}
	if selected {
		req.Targets = append(req.Targets, assetTargets...)
		origin = "asset_query"
	}
	if len(req.Targets) == 0 {
		return nil, nil, errValidation("targets is empty")
	}
	targets, skipped := target.Parse(req.Targets)
	skipped = append(assetSkipped, skipped...)
	if len(targets) == 0 {
		return nil, nil, errValidation("no valid targets")
	}
	targets, err = s.expandASNs(ctx, targets)
	if err != nil {
		return nil, nil, err
	}
	if err := enforceRuntimeBlocklist(targets, runtimeCfg); err != nil {
		return nil, nil, err
	}
	if err := enforceEntryScope(proj, targets); err != nil {
		return nil, nil, err
	}
	// Discovery strategy (ADR 0009): materialize the strategy template with
	// the user params (strict decode) merged into the strategy defaults; the
	// template's feedback policies drive the event-driven expansion.
	var tmplPtr *pipeline.Template
	if req.Strategy != "" {
		dp := discovery.Params{}
		if len(req.Params) > 0 && !bytes.Equal(bytes.TrimSpace(req.Params), []byte("null")) {
			dec := json.NewDecoder(bytes.NewReader(req.Params))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&dp); err != nil {
				return nil, nil, errValidation("params: " + err.Error() + " (allowed: max_rounds, max_jobs_per_stage, tags, severities, no_brute)")
			}
		}
		tmpl, err := discovery.Template(req.Strategy, dp)
		if err != nil {
			return nil, nil, errValidation(err.Error())
		}
		tmplPtr = &tmpl
		// The vuln strategy (and the full strategy's vuln stage) carries its
		// nuclei tag selection in the scan's capability options (ADR 0008
		// job snapshot): user Tags override the curated presets; merged into
		// any explicit policy override.
		if req.Strategy == "vuln" || req.Strategy == "full" {
			tags := dp.Tags
			if len(tags) == 0 {
				tags = discovery.DefaultVulnTags
			}
			// DAST appends the fuzzing template set to whatever tag list is
			// in play (curated or user-provided), so deep injection checks run
			// alongside the exposure surface.
			if dp.Dast {
				tags = appendTag(tags, "dast")
			}
			severities := dp.Severities
			if len(severities) == 0 {
				severities = discovery.DefaultVulnSeverities
			}
			var ov policy.ScanPolicy
			if len(req.Override) > 0 && !bytes.Equal(bytes.TrimSpace(req.Override), []byte("null")) {
				if err := json.Unmarshal(req.Override, &ov); err != nil {
					return nil, nil, errValidation("override: " + err.Error())
				}
			}
			ov.Capability.Vuln.Tags = tags
			ov.Capability.Vuln.Severities = severities
			if b, err := json.Marshal(ov); err == nil {
				req.Override = b
			}
		}
	}
	// Custom pipeline (ADR 0010): a Pipeline name matching neither a built-in
	// template nor a discovery strategy resolves to a stored user spec; the
	// spec snapshot rides onto the scan for replay/review.
	var specSnapshot json.RawMessage
	if req.Strategy == "" && req.Pipeline != "" {
		if _, builtin := pipeline.TemplateByName(req.Pipeline); !builtin && s.pipelines != nil {
			cp, err := s.pipelines.Resolve(ctx, req.Pipeline)
			if err != nil {
				return nil, nil, err
			}
			res := s.pipelines.Compile(cp)
			if !res.OK() {
				return nil, nil, errValidation("pipeline " + strconv.Quote(cp.Name) + " does not compile: " + firstDiagnostic(res))
			}
			tmpl := res.Template
			tmplPtr = &tmpl
			specSnapshot = cp.Spec
			origin = "pipeline"
		}
	}
	// Strict override decode: unknown/misspelled keys fail the request
	// instead of being silently swallowed (audit P1-4).
	var override *policy.ScanPolicy
	if len(req.Override) > 0 {
		o, err := policy.UnmarshalStrict(req.Override)
		if err != nil {
			return nil, nil, errValidation(err.Error())
		}
		override = o
	}
	enforcement := enforcementFor(proj)
	enforcement.BlockedDomains = append(enforcement.BlockedDomains, runtimeCfg.BlockedDomains...)
	if enforcement.Egress != nil {
		enforcement.Egress.DenyCIDRs = append(enforcement.Egress.DenyCIDRs, runtimeCfg.BlockedCIDRs...)
	}
	executionMode := model.ExecutionDAG
	if req.Strategy != "" && req.Strategy != "vuln" {
		executionMode = model.ExecutionRecipe
	}
	plan, err := s.planner.Plan(planner.Request{
		ProjectID:     req.ProjectID,
		Name:          req.Name,
		BatchID:       req.BatchID,
		ScheduleID:    req.ScheduleID,
		Targets:       targets,
		Preset:        req.Preset,
		PolicyDefault: policyDefault,
		Pipeline:      req.Pipeline,
		ExecutionMode: executionMode,
		Template:      tmplPtr,
		Spec:          specSnapshot,
		Override:      override,
		Confirm:       req.Confirm,
		Origin:        origin,
		ProxyURL:      s.proxyFor(ctx, proj),
		Enforcement:   enforcement,
		Auth:          authFromProject(proj),
	})
	if err != nil {
		return nil, nil, err
	}
	return plan, skipped, nil
}

// resolveAssetTargets materializes selected assets into scan targets. The
// selection is always constrained to the scan's project, including when the
// caller supplied a query containing another project id.
func (s *ScanService) resolveAssetTargets(ctx context.Context, projectID string, ids []string, selection *asset.AssetQuery) ([]string, []target.Skipped, bool, error) {
	if len(ids) == 0 && selection == nil {
		return nil, nil, false, nil
	}
	q := asset.AssetQuery{ProjectID: projectID, IDs: ids}
	if selection != nil {
		q = *selection
		q.ProjectID = projectID
		q.IDs = append(q.IDs, ids...)
	}
	q.Limit, q.Offset = 0, 0
	total, err := s.queries.CountAssets(ctx, q)
	if err != nil {
		return nil, nil, true, err
	}
	if total == 0 {
		return nil, nil, true, errValidation("asset selection is empty")
	}
	if total > 5000 {
		return nil, nil, true, errValidation("asset selection exceeds 5000; narrow the filter or select fewer assets")
	}
	var assets []*asset.Asset
	for offset := 0; offset < total; offset += 1000 {
		q.Limit, q.Offset = 1000, offset
		page, err := s.queries.ListAssets(ctx, q)
		if err != nil {
			return nil, nil, true, err
		}
		assets = append(assets, page...)
	}
	targets := make([]string, 0, len(assets))
	var skipped []target.Skipped
	seen := map[string]struct{}{}
	for _, a := range assets {
		value, ok := assetTarget(a)
		if !ok || value == "" {
			skipped = append(skipped, target.Skipped{Raw: a.Value, Reason: "unsupported asset type " + string(a.Type)})
			continue
		}
		if _, dup := seen[value]; dup {
			continue
		}
		seen[value] = struct{}{}
		targets = append(targets, value)
	}
	if len(targets) == 0 {
		return nil, skipped, true, errValidation("selected assets contain no scannable targets")
	}
	return targets, skipped, true, nil
}

func assetTarget(a *asset.Asset) (string, bool) {
	value := strings.TrimSpace(a.Value)
	switch a.Type {
	case asset.TypeURL, asset.TypeWebApp, asset.TypeDomain, asset.TypeSubdomain, asset.TypeIP:
		return value, true
	case asset.TypeEndpoint:
		if i := strings.IndexByte(value, ' '); i > 0 {
			value = value[i+1:]
		}
		return strings.TrimSpace(value), true
	case asset.TypeVulnerability:
		v, _ := a.Attrs["matched_url"].(string)
		return strings.TrimSpace(v), strings.TrimSpace(v) != ""
	case asset.TypeService:
		parts := strings.Split(value, "/")
		if len(parts) != 3 {
			return "", false
		}
		scheme := parts[2]
		if scheme == "" || scheme == "tcp" {
			if parts[1] == "443" {
				scheme = "https"
			} else {
				scheme = "http"
			}
		}
		return scheme + "://" + scanHostPort(parts[0], parts[1]), true
	case asset.TypePort:
		parts := strings.Split(value, "/")
		if len(parts) < 2 {
			return "", false
		}
		scheme := "http"
		if parts[1] == "443" {
			scheme = "https"
		}
		return scheme + "://" + scanHostPort(parts[0], parts[1]), true
	default:
		return "", false
	}
}

func scanHostPort(host, port string) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return host + ":" + port
}

// appendTag adds tag to list unless already present (case-insensitive).
func appendTag(list []string, tag string) []string {
	for _, t := range list {
		if strings.EqualFold(t, tag) {
			return list
		}
	}
	return append(list, tag)
}

// enforcementFor resolves the project's scope + egress into the serializable
// enforcement payload that rides every stage/job snapshot (audit P0-2):
// executors re-check targets against it before any packet leaves the
// platform. Egress applies the safe default when the project sets nothing.
func enforcementFor(proj *asset.Project) *policy.Enforcement {
	en := &policy.Enforcement{
		ScopeDomains: proj.ScopeDomains,
		ScopeCIDRs:   proj.ScopeCIDRs,
	}
	e := egressFromProject(proj.EgressPolicy)
	rules := &policy.EgressRules{DenyPrivate: e.DenyPrivate, DenyMetadata: e.DenyMetadata}
	for _, p := range e.AllowCIDRs {
		rules.AllowCIDRs = append(rules.AllowCIDRs, p.String())
	}
	for _, p := range e.DenyCIDRs {
		rules.DenyCIDRs = append(rules.DenyCIDRs, p.String())
	}
	en.Egress = rules
	return en
}

func enforceRuntimeBlocklist(targets []*model.Target, cfg RuntimeConfig) error {
	if len(cfg.BlockedDomains) == 0 && len(cfg.BlockedCIDRs) == 0 {
		return nil
	}
	prefixes := make([]netip.Prefix, 0, len(cfg.BlockedCIDRs))
	for _, raw := range cfg.BlockedCIDRs {
		if prefix, err := netip.ParsePrefix(raw); err == nil {
			prefixes = append(prefixes, prefix.Masked())
		}
	}
	for _, item := range targets {
		host := item.Value
		if parsed, err := url.Parse(host); err == nil && parsed.Hostname() != "" {
			host = parsed.Hostname()
		}
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		for _, domain := range cfg.BlockedDomains {
			if host == domain || strings.HasSuffix(host, "."+domain) {
				return errValidation("target " + item.Value + " is blocked by system security policy")
			}
		}
		for _, prefix := range prefixes {
			if ip, err := netip.ParseAddr(host); err == nil && prefix.Contains(ip) {
				return errValidation("target " + item.Value + " is blocked by system security policy")
			}
			if cidr, err := netip.ParsePrefix(host); err == nil && (prefix.Overlaps(cidr) || cidr.Overlaps(prefix)) {
				return errValidation("target " + item.Value + " is blocked by system security policy")
			}
		}
	}
	return nil
}

// WithProxies wires the proxy-pool service (platform default + per-project
// selection). When set, every NEW scan resolves its outbound proxy through
// the pool; already-running jobs keep the proxy their policy snapshot
// carried.
func (s *ScanService) WithProxies(p *ProxyService) *ScanService {
	s.proxies = p
	return s
}

// proxyFor resolves the effective outbound proxy for a scan from the
// project's egress_policy.proxy_id selection: "" = platform default,
// "direct" = explicit direct, "<id>" = that pool entry (ADR 0008 successor).
func (s *ScanService) proxyFor(ctx context.Context, proj *asset.Project) string {
	if s.proxies == nil {
		return ""
	}
	return s.proxies.ResolveEffective(ctx, proxyIDOf(proj))
}

// proxyIDOf extracts the project's proxy selection (missing/invalid → ""
// = inherit the platform default).
func proxyIDOf(proj *asset.Project) string {
	if proj.EgressPolicy == nil {
		return ""
	}
	if v, ok := proj.EgressPolicy["proxy_id"].(string); ok {
		return v
	}
	return ""
}

// expandASNs resolves AS-number targets (e.g. "AS15133") into their announced
// CIDR prefixes before planning, so the estimate/confirmation gate covers
// the real address space (architecture §8.6). Non-ASN targets pass through.
func (s *ScanService) expandASNs(ctx context.Context, targets []*model.Target) ([]*model.Target, error) {
	if s.asn == nil {
		for _, t := range targets {
			if t.Type == model.TargetASN {
				return nil, errValidation("ASN targets require an ASN resolver (not configured)")
			}
		}
		return targets, nil
	}
	out := make([]*model.Target, 0, len(targets))
	for _, t := range targets {
		if t.Type != model.TargetASN {
			out = append(out, t)
			continue
		}
		num, err := parseASN(t.Value)
		if err != nil {
			return nil, errValidation(err.Error())
		}
		rec, err := s.asn.ResolveASN(ctx, num)
		if err != nil {
			return nil, fmt.Errorf("resolve %s: %w", t.Value, err)
		}
		for _, prefix := range rec.Prefixes {
			out = append(out, &model.Target{
				Type:         model.TargetCIDR,
				Value:        prefix,
				ExpandedFrom: t.Value,
			})
		}
	}
	return out, nil
}

func parseASN(v string) (uint32, error) {
	v = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(v)), "AS")
	var n uint32
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n == 0 {
		return 0, fmt.Errorf("invalid ASN %q", v)
	}
	return n, nil
}

// enforceEntryScope applies scope validation at the API boundary: with a
// scoped project, every target must fall inside the scope (architecture §15.1).
func enforceEntryScope(proj *asset.Project, targets []*model.Target) error {
	if len(proj.ScopeDomains) == 0 && len(proj.ScopeCIDRs) == 0 {
		return nil
	}
	var violations []string
	for _, t := range targets {
		if !targetInScope(proj, t) {
			violations = append(violations, t.Value)
		}
	}
	if len(violations) > 0 {
		return errValidation(fmt.Sprintf("targets out of project scope: %s", strings.Join(violations, ", ")))
	}
	return nil
}

func targetInScope(proj *asset.Project, t *model.Target) bool {
	host := t.Value
	switch t.Type {
	case model.TargetURL:
		if i := strings.Index(host, "://"); i >= 0 {
			host = host[i+3:]
		}
		if i := strings.IndexAny(host, "/?#"); i >= 0 {
			host = host[:i]
		}
		if i := strings.LastIndex(host, ":"); i > 0 && !strings.Contains(host[i+1:], ":") {
			host = host[:i]
		}
	case model.TargetCIDR, model.TargetIPRange, model.TargetASN:
		// Expansive targets are bounded by the expansion budget + two-phase
		// confirmation; scope is re-enforced at job materialization.
		return true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		for _, c := range proj.ScopeCIDRs {
			if p, err := netip.ParsePrefix(c); err == nil && p.Contains(ip.Unmap()) {
				return true
			}
		}
		return len(proj.ScopeCIDRs) == 0
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range proj.ScopeDomains {
		d = strings.ToLower(strings.TrimSuffix(d, "."))
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return len(proj.ScopeDomains) == 0
}

// ScanDetail is a scan with its stages.
type ScanDetail struct {
	*model.Scan
	Stages []*model.Stage `json:"stages"`
}

// Get returns a scan with stages.
// scanRef resolves the full scan_ id from the public addressing form: a
// plain integer seq ("1") or the full id itself.
func (s *ScanService) scanRef(ctx context.Context, idOrSeq string) (string, error) {
	if seq, ok := refSeq(idOrSeq); ok {
		sc, err := s.store.GetScanBySeq(ctx, seq)
		if err != nil {
			return "", err
		}
		return sc.ID, nil
	}
	return idOrSeq, nil
}

// ResolveID exposes the public addressing form (seq "1" or full id) to
// plumbing that filters by the raw id (asset queries, MCP filters).
func (s *ScanService) ResolveID(ctx context.Context, idOrSeq string) (string, error) {
	return s.scanRef(ctx, idOrSeq)
}

// Get returns one scan (full id or public seq) with stages and progress.
func (s *ScanService) Get(ctx context.Context, id string) (*ScanDetail, error) {
	id, err := s.scanRef(ctx, id)
	if err != nil {
		return nil, err
	}
	sc, err := s.store.GetScan(ctx, id)
	if err != nil {
		return nil, err
	}
	stages, err := s.store.ListStages(ctx, id)
	if err != nil {
		return nil, err
	}
	s.decorateScan(ctx, sc)
	return &ScanDetail{Scan: sc, Stages: stages}, nil
}

func (s *ScanService) decorateScan(ctx context.Context, sc *model.Scan) {
	if sc == nil || sc.TargetSetID == "" {
		return
	}
	if set, err := s.store.GetTargetSet(ctx, sc.TargetSetID); err == nil {
		sc.Name = set.Name
	}
	targets, err := s.store.ListTargets(ctx, sc.TargetSetID, 0, 1000)
	if err != nil {
		return
	}
	sc.Targets = make([]string, 0, len(targets))
	for _, item := range targets {
		sc.Targets = append(sc.Targets, item.Value)
	}
}

// List returns scans matching the query.
func (s *ScanService) List(ctx context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	items, err := s.store.ListScans(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, sc := range items {
		s.decorateScan(ctx, sc)
	}
	return items, nil
}

// Count returns the total matching a scan query (server-driven UI paging).
func (s *ScanService) Count(ctx context.Context, q model.ScanQuery) (int, error) {
	return s.store.CountScans(ctx, q)
}

// Pause requests a pause (drain or graceful).
func (s *ScanService) Pause(ctx context.Context, scanID, mode string) error {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return err
	}
	return s.sch.Pause(ctx, id, mode)
}

// Resume continues a paused scan.
func (s *ScanService) Resume(ctx context.Context, scanID string) error {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return err
	}
	return s.sch.Resume(ctx, id)
}

// Cancel aborts a scan.
func (s *ScanService) Cancel(ctx context.Context, scanID string) error {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return err
	}
	return s.sch.Cancel(ctx, id)
}

// Retry re-queues a scan's failed jobs.
func (s *ScanService) Retry(ctx context.Context, scanID string) error {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return err
	}
	return s.sch.Retry(ctx, id)
}

// Restart creates a fresh run from the immutable input target snapshot. It
// deliberately uses the current policy and scope instead of stale proxy or
// guard addresses from the old job snapshots.
func (s *ScanService) Restart(ctx context.Context, ref string) (*CreateScanResult, error) {
	sc, err := s.Get(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !sc.Status.Terminal() {
		return nil, fmt.Errorf("%w: only terminal scans can be restarted", model.ErrInvalidState)
	}
	set, err := s.store.GetTargetSet(ctx, sc.TargetSetID)
	if err != nil {
		return nil, err
	}
	targets, err := s.store.ListTargets(ctx, sc.TargetSetID, 0, 10000)
	if err != nil {
		return nil, err
	}
	raw := make([]string, 0, len(targets))
	for _, item := range targets {
		raw = append(raw, item.Value)
	}
	req := CreateScanRequest{ProjectID: sc.ProjectID, Name: set.Name + "（重跑）", Targets: raw, Preset: "normal", Confirm: true}
	if discovery.IsStrategy(sc.Pipeline) {
		req.Strategy = sc.Pipeline
	} else {
		req.Pipeline = sc.Pipeline
	}
	return s.Create(ctx, req)
}

// Delete removes a terminal scan and its scan-attributed records (stages,
// jobs, events, observations, outputs). Discovered assets stay — they are
// the project's asset graph, not the scan's property. Non-terminal scans
// are rejected with a 409 (cancel them first) so workers never write into
// deleted rows.
func (s *ScanService) Delete(ctx context.Context, ref string) error {
	sc, err := s.Get(ctx, ref)
	if err != nil {
		return err
	}
	if !sc.Status.Terminal() {
		return fmt.Errorf("%w: scan is %s; only terminal scans can be deleted (cancel it first)", model.ErrInvalidState, sc.Status)
	}
	if err := s.store.DeleteScan(ctx, sc.ID); err != nil {
		return err
	}
	s.audit.Record(ctx, audit.ActionScanDeleted, "scan", sc.ID,
		fmt.Sprintf("seq=%d pipeline=%s status=%s", sc.Seq, sc.Pipeline, sc.Status))
	return nil
}

// BatchResult reports each lifecycle action independently: one invalid state
// must not roll back successful operations on the other scans.
type BatchResult struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type BatchResponse struct {
	Succeeded int           `json:"succeeded"`
	Failed    int           `json:"failed"`
	Items     []BatchResult `json:"items"`
}

func (s *ScanService) Batch(ctx context.Context, action string, ids []string, mode string) (*BatchResponse, error) {
	if len(ids) == 0 || len(ids) > 100 {
		return nil, errValidation("ids must contain between 1 and 100 entries")
	}
	seen := map[string]struct{}{}
	res := &BatchResponse{Items: make([]BatchResult, 0, len(ids))}
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		var err error
		switch action {
		case "pause":
			if mode == "" {
				mode = "drain"
			}
			err = s.Pause(ctx, id, mode)
		case "resume":
			err = s.Resume(ctx, id)
		case "cancel":
			err = s.Cancel(ctx, id)
		case "retry":
			err = s.Retry(ctx, id)
		case "delete":
			err = s.Delete(ctx, id)
		default:
			return nil, errValidation("unsupported batch action " + action)
		}
		item := BatchResult{ID: id, OK: err == nil}
		if err != nil {
			item.Error = err.Error()
			res.Failed++
		} else {
			res.Succeeded++
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

// AppendStage appends a stage to a scan (mutable DAG).
func (s *ScanService) AppendStage(ctx context.Context, scanID string, st *model.Stage) error {
	return s.sch.AppendStage(ctx, scanID, st)
}

// ScanResults is the asset + observation output of a scan, optionally
// filtered by one asset type (per-tab pagination).
type ScanResults struct {
	ScanID       string               `json:"scan_id"`
	Assets       []*asset.Asset       `json:"assets"`
	Observations []*model.Observation `json:"observations"`
	AssetType    string               `json:"asset_type,omitempty"`
	Total        int                  `json:"total,omitempty"` // when with_total=1
	Offset       int                  `json:"offset,omitempty"`
	Limit        int                  `json:"limit,omitempty"`
}

// Results returns the assets and observations produced by a scan. A non-empty
// assetType filters the asset list server-side (frontend per-tab pagination).
// offset/limit enable paging for large scans (the old single-shot 500-cap
// silently dropped every asset beyond the value-sorted 500th row, hiding
// subdomains/webapps/vulns from the detail tabs).
func (s *ScanService) Results(ctx context.Context, scanID, assetType string, limit, offset int, withTotal bool) (*ScanResults, error) {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return nil, err
	}
	sc, err := s.store.GetScan(ctx, id)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	q := asset.AssetQuery{ProjectID: sc.ProjectID, ScanID: id, Limit: limit, Offset: offset}
	if assetType != "" {
		if !asset.Type(assetType).Valid() {
			return nil, errValidation("unknown asset type " + assetType)
		}
		q.Types = []asset.Type{asset.Type(assetType)}
	}
	assets, err := s.queries.ListAssets(ctx, q)
	if err != nil {
		return nil, err
	}
	out := &ScanResults{ScanID: id, Assets: assets, AssetType: assetType, Offset: offset, Limit: limit}
	if withTotal {
		out.Total, err = s.queries.CountAssets(ctx, q)
		if err != nil {
			return nil, err
		}
	}
	// Observations are kept for the timeline; they're not paginated by type
	// (small per-scan volume, the frontend filters by event type).
	obs, err := s.store.ListObservations(ctx, model.ObservationQuery{ScanID: id, Limit: limit})
	if err != nil {
		return nil, err
	}
	out.Observations = obs
	return out, nil
}

// ScanSummary is the overview aggregate of a scan: per-type distinct asset
// counts (from the observation timeline, exact for large scans) plus the
// aggregate progress. Frontend 概览 tab data source.
type ScanSummary struct {
	ScanID      string             `json:"scan_id"`
	AssetCounts map[string]int     `json:"asset_counts"`
	Progress    model.ScanProgress `json:"progress"`
}

// Summary returns the scan overview counts.
func (s *ScanService) Summary(ctx context.Context, scanID string) (*ScanSummary, error) {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return nil, err
	}
	sc, err := s.store.GetScan(ctx, id)
	if err != nil {
		return nil, err
	}
	counts, err := countAssetsByTypeQuery(ctx, s.queries, asset.AssetQuery{ProjectID: sc.ProjectID, ScanID: id})
	if err != nil {
		return nil, err
	}
	out := &ScanSummary{ScanID: id, AssetCounts: make(map[string]int, len(counts)), Progress: sc.Progress}
	for t, n := range counts {
		out.AssetCounts[string(t)] = n
	}
	return out, nil
}

// TargetSetView is the target summary of a scan: the target set header with
// per-type counts and a page of targets (1-based seq cursor pagination).
type TargetSetView struct {
	TargetSet *model.TargetSet `json:"target_set"`
	Targets   []*model.Target  `json:"targets"`
	FromSeq   int              `json:"from_seq"`
	NextSeq   int              `json:"next_seq"`
}

// Targets returns the target set of a scan with one page of targets.
func (s *ScanService) Targets(ctx context.Context, scanID string, fromSeq, limit int) (*TargetSetView, error) {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return nil, err
	}
	sc, err := s.store.GetScan(ctx, id)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	ts, err := s.store.GetTargetSet(ctx, sc.TargetSetID)
	if err != nil {
		return nil, err
	}
	if fromSeq < 0 {
		fromSeq = 0
	}
	targets, err := s.store.ListTargets(ctx, sc.TargetSetID, int64(fromSeq), limit)
	if err != nil {
		return nil, err
	}
	next := fromSeq
	for _, t := range targets {
		next = t.Seq
	}
	return &TargetSetView{TargetSet: ts, Targets: targets, FromSeq: fromSeq, NextSeq: next}, nil
}

// Events returns scan events after sinceSeq (SSE replay source).
func (s *ScanService) Events(ctx context.Context, scanID string, sinceSeq int64, limit int) ([]*model.ScanEvent, error) {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.GetScan(ctx, id); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	return s.store.ListEvents(ctx, id, sinceSeq, limit)
}

// EventsByType returns scan events of one type after sinceSeq — the dense
// cursor for sparse agent feeds (asset_discovered, M5.1).
func (s *ScanService) EventsByType(ctx context.Context, scanID string, sinceSeq int64, evType string, limit int) ([]*model.ScanEvent, error) {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.GetScan(ctx, id); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	return s.store.ListEventsByType(ctx, id, sinceSeq, evType, limit)
}

// ListPipelines returns the built-in pipeline templates with their stages.
func ListPipelines() []PipelineInfo {
	names := pipeline.TemplateNames()
	sort.Strings(names)
	out := make([]PipelineInfo, 0, len(names))
	for _, n := range names {
		t, _ := pipeline.TemplateByName(n)
		stages := make([]StageInfo, 0, len(t.Stages))
		for _, st := range t.Stages {
			stages = append(stages, StageInfo{
				Name:       st.Name,
				Capability: st.Capability,
				Optional:   st.Optional,
				Feedback:   st.Feedback != nil && st.Feedback.Enabled,
			})
		}
		out = append(out, PipelineInfo{Name: n, Stages: stages})
	}
	return out
}

// PipelineInfo describes a pipeline template.
type PipelineInfo struct {
	Name   string      `json:"name"`
	Stages []StageInfo `json:"stages"`
}

// StageInfo describes one stage of a pipeline template.
type StageInfo struct {
	Name       string `json:"name"`
	Capability string `json:"capability"`
	Optional   bool   `json:"optional,omitempty"`
	Feedback   bool   `json:"feedback,omitempty"`
}

// ListPolicies returns the built-in policy presets.
func ListPolicies() []string {
	return policy.PresetNames()
}

// CapabilityInfo describes a registered capability for the meta surface.
type CapabilityInfo struct {
	Name    string       `json:"name"`
	Input   string       `json:"input"`
	Output  string       `json:"output,omitempty"`
	Phase   int          `json:"phase"`
	Options []OptionInfo `json:"options,omitempty"`
}

// OptionInfo is one overridable capability option (pipeline spec whitelist).
type OptionInfo struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Desc string `json:"desc,omitempty"`
}

// ListCapabilities returns the capability registry (meta info).
func ListCapabilities() []CapabilityInfo {
	names := pipeline.CapabilityNames()
	sort.Strings(names)
	out := make([]CapabilityInfo, 0, len(names))
	for _, n := range names {
		info, _ := pipeline.Capability(n)
		ci := CapabilityInfo{
			Name:   n,
			Input:  string(info.Contract.Input),
			Output: string(info.Contract.Output),
			Phase:  info.Phase,
		}
		schema := pipeline.OptionSchema(n)
		for _, on := range pipeline.OptionNames(n) {
			of := schema[on]
			ci.Options = append(ci.Options, OptionInfo{Name: on, Kind: of.Kind, Desc: of.Desc})
		}
		out = append(out, ci)
	}
	return out
}

// ConverterInfo describes a registered stage-edge converter.
type ConverterInfo struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}

// ListConverters returns the converter registry (valid pipeline edges).
func ListConverters() []ConverterInfo {
	names := pipeline.ConverterNames()
	sort.Strings(names)
	out := make([]ConverterInfo, 0, len(names))
	for _, n := range names {
		cv, _ := pipeline.ConverterByName(n)
		out = append(out, ConverterInfo{Name: n, From: string(cv.From), To: string(cv.To)})
	}
	return out
}

// PolicyInfo describes the default policy preset platform default.
type PolicyInfo struct {
	DefaultPreset string `json:"default_preset"`
}

// ---------------------------------------------------------------------------
// Discovery strategies (ADR 0009)
// ---------------------------------------------------------------------------

// StrategyInfo describes a discovery strategy for REST/MCP/UI.
type StrategyInfo struct {
	Name        string           `json:"name"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Defaults    discovery.Params `json:"defaults"`
}

// DiscoveryParams is the user-facing strategy control shape (MCP input).
type DiscoveryParams = discovery.Params

// ListStrategies returns the discovery strategy descriptors.
func ListStrategies() []StrategyInfo {
	out := make([]StrategyInfo, 0)
	for _, s := range discovery.List() {
		out = append(out, StrategyInfo{Name: s.Name, Title: s.Title, Description: s.Description, Defaults: s.Defaults})
	}
	return out
}

// ListDiscoveries returns the discovery runs (scans created by a strategy) of
// a project, newest first.
func (s *ScanService) ListDiscoveries(ctx context.Context, projectID string, limit int) ([]*model.Scan, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return s.store.ListScans(ctx, model.ScanQuery{
		ProjectID: projectID,
		Pipelines: discovery.StrategyNames(),
		Limit:     limit,
	})
}
