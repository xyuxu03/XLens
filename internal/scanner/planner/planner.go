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
	Preset    string
	Pipeline  string
	// Template is an explicit pipeline template (ADR 0009 discovery
	// strategies). When set it takes precedence over Pipeline; the scan's
	// pipeline field records the template name either way.
	Template    *pipeline.Template
	Override    *policy.ScanPolicy
	Confirm     bool
	TargetSetID string
	Origin      string
	// ProxyURL is the effective outbound proxy for the scan (empty = direct
	// egress). The service layer derives it from the project's
	// egress_policy.use_proxy and the platform proxy config (ADR 0008).
	ProxyURL string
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
	pol, err := policy.Resolve(req.Preset, nil, req.Override)
	if err != nil {
		return nil, err
	}
	pol.ProxyURL = req.ProxyURL
	pol.Enforcement = req.Enforcement
	if err := validateExecutionCapabilities(pol); err != nil {
		return nil, err
	}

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

	stages := make([]*model.Stage, 0, len(tmpl.Stages))
	for _, st := range tmpl.Stages {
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
			Status:     model.StagePending,
			Deps:       depsOf(st),
			Inputs:     inputsOf(st),
			Feedback:   fb,
			Optional:   st.Optional,
			Batch:      batchFor(pol, st.Capability),
			Policy:     stagePolicySnapshot(pol, st.Capability),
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
		ID:          scanID,
		ProjectID:   req.ProjectID,
		TargetSetID: targetSetID,
		Pipeline:    tmpl.Name,
		Policy:      snapshot,
		Status:      model.ScanPending,
		CreatedAt:   now,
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

func batchFor(pol *policy.ScanPolicy, capability string) int {
	if e, ok := pol.Execution[capability]; ok && e.BatchSize > 0 {
		return e.BatchSize
	}
	return DefaultBatchSize
}

// stageSnapshot is the per-stage policy snapshot carried by stages and jobs:
// the execution fields (velocity + proxy) inline, plus the capability options
// and the scan-side enforcement payload (ADR 0008, audit P0-1/P0-2).
type stageSnapshot struct {
	policy.ExecutionPolicy
	Capability  json.RawMessage     `json:"capability,omitempty"`
	Enforcement *policy.Enforcement `json:"enforcement,omitempty"`
}

func stagePolicySnapshot(pol *policy.ScanPolicy, capability string) json.RawMessage {
	snap := stageSnapshot{Enforcement: pol.Enforcement}
	if e, ok := pol.Execution[capability]; ok {
		snap.ExecutionPolicy = e
	}
	// The proxy is scan-level; every job snapshot carries it so executors can
	// wire the engine per-job (ADR 0008).
	snap.ProxyURL = pol.ProxyURL
	if cs, err := pol.CapabilitySnapshot(capability); err == nil && len(cs) > 2 {
		snap.Capability = cs
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return nil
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
