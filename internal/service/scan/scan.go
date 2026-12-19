package scan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/discovery"
	scanexec "github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/target"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/rules"
)

type backgroundRunner interface {
	Go(name string, fn func(context.Context)) bool
}

// ScanService creates and drives scans through the planner + scheduler. All
// entry points funnel through here — there is no bypass path around the
// scanner core (architecture §11).
type ScanService struct {
	store    contract.EmitStore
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
	proxies *platform.ProxyService
	// now is the clock (M11d report timestamps); overridable for tests.
	now func() time.Time
	// policies resolves preset=custom:<id-or-name> into a stored policy layer.
	policies   *rules.PolicyService
	runtime    *platform.RuntimeConfigService
	background backgroundRunner
	// audit records scan deletions (批次 5); nil-safe.
	audit *platform.AuditService
	// onScanChange wakes the realtime hub after a committed mutation so
	// subscribed consoles converge without waiting for the reconcile tick.
	onScanChange func(scanID, projectID string)
	log          *slog.Logger
}

// NewScanService builds a ScanService. The outbound proxy comes from the
// proxy pool via WithProxies (absent = direct egress).
func NewScanService(store contract.EmitStore, projects asset.ProjectStore, queries asset.QueryStore,
	pl *planner.Planner, sch *scheduler.Scheduler, asn capability.ASNResolver, log *slog.Logger) *ScanService {
	return &ScanService{store: store, projects: projects, queries: queries, planner: pl, sch: sch, asn: asn, log: log, now: time.Now}
}

// WithClock overrides the clock (report timestamps; tests).
func (s *ScanService) WithClock(now func() time.Time) *ScanService { s.now = now; return s }

// WithPolicies attaches reusable project policies (preset=custom:<ref>).
func (s *ScanService) WithPolicies(p *rules.PolicyService) *ScanService { s.policies = p; return s }

func (s *ScanService) WithRuntimeConfig(r *platform.RuntimeConfigService) *ScanService {
	s.runtime = r
	return s
}

// WithAudit wires the audit recorder for scan deletions (批次 5).
func (s *ScanService) WithAudit(a *platform.AuditService) *ScanService { s.audit = a; return s }

// WithOnScanChange registers a best-effort post-commit notification hook
// (the realtime hub reconciler). It runs synchronously and must be fast.
func (s *ScanService) WithOnScanChange(fn func(scanID, projectID string)) *ScanService {
	s.onScanChange = fn
	return s
}

func (s *ScanService) notifyScanChange(scanID, projectID string) {
	if s.onScanChange != nil && scanID != "" {
		s.onScanChange(scanID, projectID)
	}
}

func (s *ScanService) scanProjectID(ctx context.Context, scanID string) string {
	if sc, err := s.store.GetScan(ctx, scanID); err == nil && sc != nil {
		return sc.ProjectID
	}
	return ""
}

// WithBackground includes authentication preflight in runtime shutdown and
// database lifecycle management. Tests without a runner keep the local fallback.
func (s *ScanService) WithBackground(background backgroundRunner) *ScanService {
	s.background = background
	return s
}

// CreateScanRequest is the payload for scan creation. Either Pipeline (a
// built-in template) or Strategy (a discovery strategy, ADR 0009) selects the
// stage set. Every selection compiles to a fixed recipe; there is no
// user-defined pipeline path.
type CreateScanRequest struct {
	ProjectID string   `json:"project_id"`
	Name      string   `json:"name"`
	Targets   []string `json:"targets"`
	// BatchID groups independent per-target scans created from one
	// multi-target submission (server-side; normally set by orchestration.BatchService).
	BatchID string `json:"batch_id,omitempty"`
	// ScheduleID links a scheduled/monitor scan to its schedule.
	ScheduleID string `json:"schedule_id,omitempty"`
	// AssetIDs / AssetQuery turn an existing result set into an immutable
	// target snapshot. They are the ARL risk-cruising workflow; normal target
	// parsing, scope enforcement and policy snapshots still apply.
	AssetIDs   []string          `json:"asset_ids,omitempty"`
	AssetQuery *asset.AssetQuery `json:"asset_query,omitempty"`
	Preset     string            `json:"preset"`
	// Pipeline names a built-in pipeline template (dns|port_scan|…). Custom
	// pipelines are no longer accepted: only the built-in catalog and the
	// fixed strategies can start a scan.
	Pipeline string `json:"pipeline"`
	// Strategy is a discovery strategy name
	// (subdomain|web|network|full|tls|vuln). Takes precedence over Pipeline
	// when set.
	Strategy string `json:"strategy,omitempty"`
	// Params are the strategy controls (strict decode: unknown fields are
	// rejected): tags, severities, no_brute and dast.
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
	// One transaction: target set + scan + stages. A mid-plan failure must not
	// leave an orphaned scan behind (a retry would otherwise create a second
	// copy).
	if err := s.store.CreateScanAggregate(ctx, plan.TargetSet, plan.Targets, plan.Scan, plan.Stages); err != nil {
		return nil, err
	}
	if err := s.sch.WakeScan(ctx, plan.Scan.ID); err != nil {
		s.log.Warn("wake scan", "scan", plan.Scan.ID, "err", err)
	}
	s.notifyScanChange(plan.Scan.ID, plan.Scan.ProjectID)
	// Auth preflight (批次 A4): an authenticated scan whose session expired
	// fails silently — every web result quietly 401s away while the scan
	// completes green. One best-effort probe with the auth material makes
	// the condition visible as an auth_invalid scan event. Fire-and-forget:
	// never blocks or fails scan creation.
	if auth := planAuth(plan); !auth.Empty() {
		if t := firstWebTarget(plan.Targets); t != "" {
			preflightCtx := context.WithoutCancel(ctx)
			var snapshot policy.ScanPolicy
			if err := json.Unmarshal(plan.Scan.Policy, &snapshot); err == nil {
				preflightCtx = scanexec.ContextWithGuard(preflightCtx, snapshot.Enforcement, snapshot.ProxyURL)
			}
			if s.background != nil {
				s.background.Go("scan auth preflight", func(context.Context) {
					preflightAuth(preflightCtx, s.store, plan.Scan.ID, t, auth, s.log)
				})
			} else {
				go preflightAuth(preflightCtx, s.store, plan.Scan.ID, t, auth, s.log)
			}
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
		return nil, nil, contract.Invalid("project_id is required")
	}
	proj, err := contract.ResolveProjectRef(ctx, s.projects, req.ProjectID)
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
	var runtimeCfg platform.RuntimeConfig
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
	policyDefault := runtimeCfg.PolicyDefault()
	if strings.HasPrefix(req.Preset, "custom:") {
		if s.policies == nil {
			return nil, nil, contract.Invalid("custom policies are not configured")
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
		return nil, nil, contract.Invalid("targets is empty")
	}
	targets, skipped := target.Parse(req.Targets)
	skipped = append(assetSkipped, skipped...)
	if len(targets) == 0 {
		return nil, nil, contract.Invalid("no valid targets")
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
	// Discovery strategy (ADR 0009): materialize the fixed strategy recipe
	// with the user params (strict decode); the recipe's phases execute in
	// ordinal order.
	var tmplPtr *pipeline.Template
	if req.Strategy != "" {
		dp := discovery.Params{}
		if len(req.Params) > 0 && !bytes.Equal(bytes.TrimSpace(req.Params), []byte("null")) {
			dec := json.NewDecoder(bytes.NewReader(req.Params))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&dp); err != nil {
				return nil, nil, contract.Invalid("params: " + err.Error() + " (allowed: tags, severities, no_brute, dast)")
			}
		}
		tmpl, err := discovery.Template(req.Strategy, dp)
		if err != nil {
			return nil, nil, contract.Invalid(err.Error())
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
			// alongside the exposure surface. DAST is a vuln-strategy modifier:
			// full stays a curated, lighter nuclei sweep so its deep-injection
			// behaviour cannot be enabled implicitly through the API.
			if dp.Dast && req.Strategy == "vuln" {
				tags = appendTag(tags, "dast")
			}
			severities := dp.Severities
			if len(severities) == 0 {
				severities = discovery.DefaultVulnSeverities
			}
			var ov policy.ScanPolicy
			if len(req.Override) > 0 && !bytes.Equal(bytes.TrimSpace(req.Override), []byte("null")) {
				if err := json.Unmarshal(req.Override, &ov); err != nil {
					return nil, nil, contract.Invalid("override: " + err.Error())
				}
			}
			ov.Capability.Vuln.Tags = tags
			ov.Capability.Vuln.Severities = severities
			if b, err := json.Marshal(ov); err == nil {
				req.Override = b
			}
		}
	} else if req.Pipeline != "" {
		// Built-in product templates only: custom pipelines were removed
		// alongside the mutable-DAG executor, and the legacy multi-stage
		// template names are no longer accepted entry points.
		if _, builtin := pipeline.TemplateByName(req.Pipeline); !builtin || !rules.IsProductPipeline(req.Pipeline) {
			return nil, nil, contract.Invalid("unknown pipeline " + strconv.Quote(req.Pipeline) + "; use a built-in template or a discovery strategy")
		}
	}
	// Strict override decode: unknown/misspelled keys fail the request
	// instead of being silently swallowed (audit P1-4).
	var override *policy.ScanPolicy
	if len(req.Override) > 0 {
		o, err := policy.UnmarshalStrict(req.Override)
		if err != nil {
			return nil, nil, contract.Invalid(err.Error())
		}
		override = o
	}
	enforcement := enforcementFor(proj)
	enforcement.BlockedDomains = append(enforcement.BlockedDomains, runtimeCfg.BlockedDomains...)
	if enforcement.Egress != nil {
		enforcement.Egress.DenyCIDRs = append(enforcement.Egress.DenyCIDRs, runtimeCfg.BlockedCIDRs...)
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
		Template:      tmplPtr,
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
		return nil, nil, true, contract.Invalid("asset selection is empty")
	}
	if total > 5000 {
		return nil, nil, true, contract.Invalid("asset selection exceeds 5000; narrow the filter or select fewer assets")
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
		return nil, skipped, true, contract.Invalid("selected assets contain no scannable targets")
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
	e := contract.EgressFromProject(proj.EgressPolicy)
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

func enforceRuntimeBlocklist(targets []*model.Target, cfg platform.RuntimeConfig) error {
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
				return contract.Invalid("target " + item.Value + " is blocked by system security policy")
			}
		}
		for _, prefix := range prefixes {
			if ip, err := netip.ParseAddr(host); err == nil && prefix.Contains(ip) {
				return contract.Invalid("target " + item.Value + " is blocked by system security policy")
			}
			if cidr, err := netip.ParsePrefix(host); err == nil && (prefix.Overlaps(cidr) || cidr.Overlaps(prefix)) {
				return contract.Invalid("target " + item.Value + " is blocked by system security policy")
			}
		}
	}
	return nil
}

// WithProxies wires the proxy-pool service (platform default + per-project
// selection). When set, every NEW scan resolves its outbound proxy through
// the pool; already-running jobs keep the proxy their policy snapshot
// carried.
func (s *ScanService) WithProxies(p *platform.ProxyService) *ScanService {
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
				return nil, contract.Invalid("ASN targets require an ASN resolver (not configured)")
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
			return nil, contract.Invalid(err.Error())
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
		return contract.Invalid(fmt.Sprintf("targets out of project scope: %s", strings.Join(violations, ", ")))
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
	if seq, ok := contract.RefSeq(idOrSeq); ok {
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
	targets, err := s.store.ListTargets(ctx, sc.TargetSetID, 0, scanListTargetLimit)
	if err != nil {
		return
	}
	sc.Targets = make([]string, 0, len(targets))
	for _, item := range targets {
		sc.Targets = append(sc.Targets, item.Value)
	}
}

// scanListTargetLimit bounds the target values a scan carries on list and
// detail responses; the full target set stays on the dedicated targets page.
const scanListTargetLimit = 1000

// decorateScans fills the target-set name and the first scanListTargetLimit
// target values of a page of scans in TWO bounded queries — target sets by
// id, then per-set target values — instead of GetTargetSet + ListTargets per
// scan (the N+1 the scan list used to run). Like the single-scan decoration
// it is best-effort: on a read failure the page is returned undecorated,
// never failed, and a readable group still decorates the later group.
func (s *ScanService) decorateScans(ctx context.Context, items []*model.Scan) {
	if len(items) == 0 {
		return
	}
	ids := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, sc := range items {
		if sc == nil || sc.TargetSetID == "" {
			continue
		}
		if _, dup := seen[sc.TargetSetID]; dup {
			continue
		}
		seen[sc.TargetSetID] = struct{}{}
		ids = append(ids, sc.TargetSetID)
	}
	if len(ids) == 0 {
		return
	}
	sets, err := s.store.GetTargetSetsByIDs(ctx, ids)
	if err != nil {
		s.log.Warn("scan list: read target sets", "err", err)
		sets = nil // names stay unset; target values are still attempted
	}
	values, err := s.store.ListTargetValuesBySet(ctx, ids, scanListTargetLimit)
	if err != nil {
		s.log.Warn("scan list: read targets", "err", err)
		return
	}
	setsByID := make(map[string]*model.TargetSet, len(sets))
	for _, set := range sets {
		setsByID[set.ID] = set
	}
	for _, sc := range items {
		if sc == nil || sc.TargetSetID == "" {
			continue
		}
		if set := setsByID[sc.TargetSetID]; set != nil {
			sc.Name = set.Name
		}
		// An existing set with no targets decorates as an empty list, and a
		// set larger than the limit is truncated — both exactly like the
		// per-scan decoration.
		vals := values[sc.TargetSetID]
		sc.Targets = make([]string, 0, len(vals))
		sc.Targets = append(sc.Targets, vals...)
	}
}

// List returns scans matching the query.
func (s *ScanService) List(ctx context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	items, err := s.store.ListScans(ctx, q)
	if err != nil {
		return nil, err
	}
	s.decorateScans(ctx, items)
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
	projectID := s.scanProjectID(ctx, id)
	if err := s.sch.Pause(ctx, id, mode); err != nil {
		return err
	}
	s.notifyScanChange(id, projectID)
	return nil
}

// Resume continues a paused scan.
func (s *ScanService) Resume(ctx context.Context, scanID string) error {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return err
	}
	projectID := s.scanProjectID(ctx, id)
	if err := s.sch.Resume(ctx, id); err != nil {
		return err
	}
	s.notifyScanChange(id, projectID)
	return nil
}

// Cancel aborts a scan.
func (s *ScanService) Cancel(ctx context.Context, scanID string) error {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return err
	}
	projectID := s.scanProjectID(ctx, id)
	if err := s.sch.Cancel(ctx, id); err != nil {
		return err
	}
	s.notifyScanChange(id, projectID)
	return nil
}

// Retry re-queues a scan's failed jobs.
func (s *ScanService) Retry(ctx context.Context, scanID string) error {
	id, err := s.scanRef(ctx, scanID)
	if err != nil {
		return err
	}
	projectID := s.scanProjectID(ctx, id)
	if err := s.sch.Retry(ctx, id); err != nil {
		return err
	}
	s.notifyScanChange(id, projectID)
	return nil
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
	s.notifyScanChange(sc.ID, sc.ProjectID)
	return nil
}

// BatchResult reports each lifecycle action independently: one invalid state
// must not roll back successful operations on the other scans. ID is the
// normalized full scan id; Status carries the current persisted status when a
// conflict was observed (best-effort, empty when unknown).
type BatchResult struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Status string `json:"status,omitempty"`
}

type BatchResponse struct {
	Succeeded int           `json:"succeeded"`
	Failed    int           `json:"failed"`
	Items     []BatchResult `json:"items"`
}

func (s *ScanService) Batch(ctx context.Context, action string, ids []string, mode string) (*BatchResponse, error) {
	if len(ids) == 0 || len(ids) > 100 {
		return nil, contract.Invalid("ids must contain between 1 and 100 entries")
	}
	seen := map[string]struct{}{}
	res := &BatchResponse{Items: make([]BatchResult, 0, len(ids))}
	for _, raw := range ids {
		// Normalize the public addressing form (seq "1" or full id) before
		// dedup so "1" and "scan_..." collapse into one operation instead of
		// running the same scan twice.
		id, refErr := s.scanRef(ctx, raw)
		if refErr != nil {
			res.Failed++
			res.Items = append(res.Items, BatchResult{ID: raw, Error: refErr.Error()})
			continue
		}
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
			return nil, contract.Invalid("unsupported batch action " + action)
		}
		item := BatchResult{ID: id, OK: err == nil}
		if err != nil {
			item.Error = err.Error()
			item.Status = s.currentStatus(ctx, id)
			res.Failed++
		} else {
			res.Succeeded++
			s.notifyScanChange(id, "")
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

// currentStatus reads the persisted status of a scan for batch conflict
// reporting. It is best-effort: a deleted/unreadable scan reports "".
func (s *ScanService) currentStatus(ctx context.Context, id string) string {
	sc, err := s.store.GetScan(ctx, id)
	if err != nil {
		return ""
	}
	return string(sc.Status)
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
//
// includeObservations controls the timeline payload: the asset results tab
// passes false (observation paging is independent, see Observations), while
// the report keeps the historical behaviour of including it.
func (s *ScanService) Results(ctx context.Context, scanID, assetType string, limit, offset int, withTotal, includeObservations bool) (*ScanResults, error) {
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
			return nil, contract.Invalid("unknown asset type " + assetType)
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
	if includeObservations {
		// Observations are kept for the timeline; they're not paginated by type
		// (small per-scan volume, the frontend filters by event type).
		obs, err := s.store.ListObservations(ctx, model.ObservationQuery{ScanID: id, Limit: limit})
		if err != nil {
			return nil, err
		}
		out.Observations = obs
	}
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
	counts, err := contract.CountAssetsByTypeQuery(ctx, s.queries, asset.AssetQuery{ProjectID: sc.ProjectID, ScanID: id})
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
	// Loaded is the number of targets loaded through this page (next_seq); the
	// authoritative total is target_set.count. HasMore reports whether more
	// targets follow. Additive fields for the 501-target title/coverage case.
	Loaded  int  `json:"loaded"`
	HasMore bool `json:"has_more"`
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
	if targets == nil {
		targets = []*model.Target{}
	}
	next := fromSeq
	for _, t := range targets {
		next = t.Seq
	}
	loaded := next
	if ts.Count > 0 && loaded > ts.Count {
		loaded = ts.Count
	}
	return &TargetSetView{
		TargetSet: ts,
		Targets:   targets,
		FromSeq:   fromSeq,
		NextSeq:   next,
		Loaded:    loaded,
		HasMore:   next < ts.Count,
	}, nil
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
