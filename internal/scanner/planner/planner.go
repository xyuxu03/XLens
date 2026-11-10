// Package planner materializes a target list + policy + pipeline template into
// a concrete scan plan: an expanded target list, an ExpansionEstimate (with
// two-phase confirmation) and the stage DAG (ADR 0004 / architecture §5, §8.7).
package planner

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// DefaultBatchSize is the fallback job batch size when the policy does not set one.
const DefaultBatchSize = 100

// Request describes a plan request.
type Request struct {
	ProjectID string
	Name      string
	Targets   []*model.Target
	// BatchID groups per-target scans created from one multi-target run.
	BatchID string
	// ScheduleID links the scan to its schedule (monitor/cron history).
	ScheduleID    string
	Preset        string
	Pipeline      string
	ExecutionMode model.ExecutionMode
	// Template is an explicit pipeline template (ADR 0009 discovery
	// strategies). When set it takes precedence over Pipeline; the scan's
	// pipeline field records the template name either way.
	Template *pipeline.Template
	// Spec is the resolved pipeline spec snapshot (ADR 0010): stamped onto
	// the scan for replay/clone/review.
	Spec json.RawMessage
	// PolicyDefault is a stored project policy overlay. It takes precedence
	// over the builtin preset but remains below the per-request Override.
	PolicyDefault *policy.ScanPolicy
	Override      *policy.ScanPolicy
	Confirm       bool
	TargetSetID   string
	Origin        string
	// ProxyURL is the effective outbound proxy for the scan (empty = direct
	// egress). The service layer derives it from the project's
	// egress_policy.proxy_id selection and the proxy pool (platform default).
	ProxyURL string
	// Auth is the project's HTTP auth material (headers/cookies) applied to
	// web-facing capabilities. The service layer reads it from the project's
	// config.auth and may layer a per-scan override on top.
	Auth policy.AuthOptions
	// Enforcement is the resolved scope + egress payload of the project
	// (audit P0-2): carried on the policy so every stage/job snapshot embeds
	// it and executors re-check targets before dispatching to engines.
	Enforcement *policy.Enforcement
}

// Plan is the materialized scan plan. When RequiresConfirmation is true only
// Estimate is populated and no scan/stage/target rows are produced.
type Plan struct {
	Scan                 *model.Scan
	Stages               []*model.Stage
	Targets              []*model.Target
	TargetSet            *model.TargetSet
	Estimate             *ExpansionEstimate
	RequiresConfirmation bool
}

// Planner materializes scan plans.
type Planner struct {
	cidr  capability.CIDRTool
	now   func() time.Time
	newID func() string
}

// New builds a Planner. cidrTool may be nil (expansion is then left to runtime).
func New(cidrTool capability.CIDRTool) *Planner {
	return &Planner{
		cidr:  cidrTool,
		now:   time.Now,
		newID: func() string { return uuid.NewString() },
	}
}

// WithClock and WithIDs allow deterministic tests.
func (p *Planner) WithClock(now func() time.Time) *Planner { p.now = now; return p }
func (p *Planner) WithIDs(f func() string) *Planner        { p.newID = f; return p }

// Plan materializes the request. It validates the template and policy, computes
// the expansion estimate and (unless confirmation is required and not given)
// produces the scan, stage DAG and expanded targets.
func (p *Planner) Plan(req Request) (*Plan, error) {
	if len(req.Targets) == 0 {
		return nil, fmt.Errorf("no targets")
	}
	var tmpl pipeline.Template
	if req.Template != nil {
		tmpl = *req.Template
	} else {
		t, ok := pipeline.TemplateByName(req.Pipeline)
		if !ok {
			return nil, fmt.Errorf("unknown pipeline %q", req.Pipeline)
		}
		tmpl = t
	}
	if err := pipeline.ValidateTemplate(tmpl); err != nil {
		return nil, err
	}
	pol, err := policy.ResolveWithPolicyDefault(req.Preset, req.PolicyDefault, nil, req.Override)
	if err != nil {
		return nil, err
	}
	pol.ProxyURL = req.ProxyURL
	pol.Enforcement = req.Enforcement
	// Auth precedence: an explicit override (already merged into pol by
	// policy.Resolve) wins; otherwise the project/request auth applies.
	if pol.Auth.Empty() {
		pol.Auth = req.Auth
	}
	if err := validateExecutionCapabilities(pol); err != nil {
		return nil, err
	}
	// Fill execution defaults for every capability the template uses but the
	// preset does not define: without a timeout the worker would run the job
	// with no deadline, and without a batch size the stage would enqueue one
	// giant job. This is what makes the custom preset (no Execution map at all)
	// and uncovered capabilities safe.
	fillExecutionDefaults(pol, tmpl)

	est, err := Estimate(req.Targets, pol, p.cidr)
	if err != nil {
		return nil, err
	}
	if est.RequiresConfirmation() && !req.Confirm {
		return &Plan{Estimate: est, RequiresConfirmation: true}, nil
	}

	expanded, err := p.expand(req.Targets)
	if err != nil {
		return nil, err
	}

	targetSetID := req.TargetSetID
	if targetSetID == "" {
		targetSetID = "ts_" + p.newID()
	}
	scanID := "scan_" + p.newID()
	now := p.now()

	byType := map[string]int{}
	for i, t := range expanded {
		if t.ID == "" {
			t.ID = "tgt_" + p.newID()
		}
		t.TargetSetID = targetSetID
		// Seq is 1-based: materialization cursors use "seq > last_seq" with an
		// initial cursor of 0, so a 0-based first target would always be skipped.
		t.Seq = i + 1
		if t.State == "" {
			t.State = model.TargetStatePending
		}
		byType[string(t.Type)]++
	}

	snapshot, err := pol.Snapshot()
	if err != nil {
		return nil, err
	}

	mode := req.ExecutionMode
	if mode == "" {
		mode = model.ExecutionDAG
	}
	if mode != model.ExecutionDAG && mode != model.ExecutionRecipe {
		return nil, fmt.Errorf("unknown execution mode %q", mode)
	}
	stages := make([]*model.Stage, 0, len(tmpl.Stages))
	for i, st := range tmpl.Stages {
		var fb *model.StageFeedback
		if st.Feedback != nil && st.Feedback.Enabled {
			fb = &model.StageFeedback{
				Enabled:   true,
				MaxRounds: st.Feedback.MaxRounds,
				Budget:    st.Feedback.Budget,
			}
		}
		stages = append(stages, &model.Stage{
			ID:         "stage_" + p.newID(),
			ScanID:     scanID,
			Name:       st.Name,
			Capability: st.Capability,
			Ordinal:    i + 1,
			Status:     model.StagePending,
			Deps:       depsOf(st),
			Inputs:     inputsOf(st),
			Feedback:   fb,
			Optional:   st.Optional,
			OnFailure:  st.OnFailure,
			Batch:      batchFor(pol, st),
			Policy:     stagePolicySnapshot(pol, st),
			CreatedAt:  now,
		})
	}

	origin := req.Origin
	if origin == "" {
		origin = "inline"
	}
	ts := &model.TargetSet{
		ID:        targetSetID,
		ProjectID: req.ProjectID,
		Name:      req.Name,
		Origin:    origin,
		Count:     len(expanded),
		ByType:    byType,
		CreatedAt: now,
	}
	scan := &model.Scan{
		ID:            scanID,
		ProjectID:     req.ProjectID,
		TargetSetID:   targetSetID,
		BatchID:       req.BatchID,
		ScheduleID:    req.ScheduleID,
		Pipeline:      tmpl.Name,
		ExecutionMode: mode,
		Policy:        snapshot,
		Spec:          req.Spec,
		Status:        model.ScanPending,
		CreatedAt:     now,
	}
	return &Plan{
		Scan:      scan,
		Stages:    stages,
		Targets:   expanded,
		TargetSet: ts,
		Estimate:  est,
	}, nil
}

// expand replaces expansive targets (ip_range, cidr) with their concrete
// sub-targets; asn targets pass through to be resolved by the asn stage.
func (p *Planner) expand(targets []*model.Target) ([]*model.Target, error) {
	out := make([]*model.Target, 0, len(targets))
	for _, t := range targets {
		switch t.Type {
		case model.TargetIPRange:
			if p.cidr == nil {
				out = append(out, t)
				continue
			}
			start, end, err := rangeBounds(t.Value)
			if err != nil {
				return nil, err
			}
			cidrs, err := p.cidr.RangeToCIDRs(start, end)
			if err != nil {
				return nil, fmt.Errorf("range to cidrs %q: %w", t.Value, err)
			}
			for _, c := range cidrs {
				shards, err := ShardCIDR(p.cidr, c, DefaultShardSize)
				if err != nil {
					return nil, err
				}
				for _, s := range shards {
					out = append(out, &model.Target{
						Type:         model.TargetCIDR,
						Value:        s,
						ExpandedFrom: t.Value,
					})
				}
			}
		case model.TargetCIDR:
			if p.cidr == nil {
				out = append(out, t)
				continue
			}
			shards, err := ShardCIDR(p.cidr, t.Value, DefaultShardSize)
			if err != nil {
				return nil, err
			}
			for _, s := range shards {
				out = append(out, &model.Target{
					Type:         model.TargetCIDR,
					Value:        s,
					ExpandedFrom: t.Value,
				})
			}
		default:
			out = append(out, t)
		}
	}
	return out, nil
}

func depsOf(st pipeline.StageTemplate) []string {
	var deps []string
	seen := map[string]bool{}
	for _, e := range st.Inputs {
		if e.Feedback || e.From == pipeline.TargetSetSource || seen[e.From] {
			continue
		}
		seen[e.From] = true
		deps = append(deps, e.From)
	}
	return deps
}

func inputsOf(st pipeline.StageTemplate) []model.StageInput {
	out := make([]model.StageInput, 0, len(st.Inputs))
	for _, e := range st.Inputs {
		out = append(out, model.StageInput{From: e.From, Convert: e.Convert, Feedback: e.Feedback})
	}
	return out
}

// batchFor resolves a stage's job batch size: an explicit per-stage Batch
// wins, then the capability's execution batch, then the platform default.
func batchFor(pol *policy.ScanPolicy, st pipeline.StageTemplate) int {
	if st.Batch > 0 {
		return st.Batch
	}
	if e, ok := pol.Execution[st.Capability]; ok && e.BatchSize > 0 {
		return e.BatchSize
	}
	return DefaultBatchSize
}

// stageSnapshot is the per-stage policy snapshot carried by stages and jobs:
// the execution fields (velocity + proxy) inline, plus the capability options,
// the scan-side enforcement payload, and the auth material (ADR 0008, audit
// P0-1/P0-2).
type stageSnapshot struct {
	policy.ExecutionPolicy
	Capability  json.RawMessage     `json:"capability,omitempty"`
	Enforcement *policy.Enforcement `json:"enforcement,omitempty"`
	Auth        *policy.AuthOptions `json:"auth,omitempty"`
}

func stagePolicySnapshot(pol *policy.ScanPolicy, st pipeline.StageTemplate) json.RawMessage {
	snap := stageSnapshot{Enforcement: pol.Enforcement}
	if e, ok := pol.Execution[st.Capability]; ok {
		snap.ExecutionPolicy = e
	}
	applyExecutionOverride(&snap.ExecutionPolicy, st.Execution)
	// The proxy is scan-level; every job snapshot carries it so executors can
	// wire the engine per-job (ADR 0008). Auth likewise: project-provided
	// headers/cookies for authenticated scanning.
	snap.ProxyURL = pol.ProxyURL
	if !pol.Auth.Empty() {
		snap.Auth = &pol.Auth
	}
	if cs, err := pol.CapabilitySnapshot(st.Capability); err == nil {
		if len(st.Options) > 0 {
			cs = mergeJSON(cs, st.Options)
		}
		if len(cs) > 2 {
			snap.Capability = cs
		}
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return nil
	}
	return b
}

// applyExecutionOverride layers a stage's execution overrides onto the
// capability's execution policy (ADR 0010). Zero values keep the base.
func applyExecutionOverride(e *policy.ExecutionPolicy, ov *pipeline.ExecutionOverride) {
	if ov == nil {
		return
	}
	if ov.Concurrency > 0 {
		e.Concurrency = ov.Concurrency
	}
	if ov.QPS > 0 {
		e.QPS = ov.QPS
	}
	if ov.PPS > 0 {
		e.PPS = ov.PPS
	}
	if ov.Retry > 0 {
		e.Retry = ov.Retry
	}
	if ov.BatchSize > 0 {
		e.BatchSize = ov.BatchSize
	}
	if ov.Timeout != "" {
		if d, err := time.ParseDuration(ov.Timeout); err == nil {
			e.Timeout = d
		}
	}
}

// mergeJSON overlays stage option values onto a capability option snapshot.
func mergeJSON(base json.RawMessage, overlay map[string]any) json.RawMessage {
	m := map[string]any{}
	if len(base) > 2 {
		_ = json.Unmarshal(base, &m)
	}
	for k, v := range overlay {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		return base
	}
	return b
}

func validateExecutionCapabilities(pol *policy.ScanPolicy) error {
	for name := range pol.Execution {
		if _, ok := pipeline.Capability(name); !ok {
			return fmt.Errorf("policy execution references unknown capability %q", name)
		}
	}
	return nil
}

// fillExecutionDefaults gives every capability the template uses an execution
// policy when the resolved preset lacks one. The curated presets cover nine
// capabilities; api_extract / asn_resolve / cidr_expand — and every capability
// of a scan run under the custom preset — would otherwise carry Timeout=0 (no
// job deadline) and BatchSize=0 (one giant job per stage).
func fillExecutionDefaults(pol *policy.ScanPolicy, tmpl pipeline.Template) {
	if pol == nil {
		return
	}
	for _, st := range tmpl.Stages {
		if _, ok := pol.Execution[st.Capability]; ok {
			continue
		}
		if pol.Execution == nil {
			pol.Execution = map[string]policy.ExecutionPolicy{}
		}
		pol.Execution[st.Capability] = policy.DefaultExecution()
	}
}
