package pipeline

import "fmt"

// TargetSetSource is the pseudo-stage name for the scan's target set.
const TargetSetSource = "target_set"

// FeedbackPolicy controls an optional feedback loop on a stage.
type FeedbackPolicy struct {
	Enabled   bool `json:"enabled" yaml:"enabled"`
	MaxRounds int  `json:"max_rounds,omitempty" yaml:"max_rounds,omitempty"`
	Budget    int  `json:"budget,omitempty" yaml:"budget,omitempty"`
}

// InputEdge connects a stage input to a source (the target set or an upstream
// stage) through an explicit converter. An empty Convert means identity, which
// requires the source record kind to equal the capability's input kind.
//
// A Feedback edge may reference a stage declared LATER in the template (e.g.
// resolve ← tls SANs): it is only consumed on feedback re-opens, never gates
// the first materialization, and is excluded from stage Deps.
type InputEdge struct {
	From     string `json:"from" yaml:"from"`
	Convert  string `json:"convert,omitempty" yaml:"convert,omitempty"`
	Feedback bool   `json:"feedback,omitempty" yaml:"feedback,omitempty"`
}

// StageTemplate is one node of a pipeline template.
type StageTemplate struct {
	Name       string          `json:"name" yaml:"name"`
	Capability string          `json:"capability" yaml:"capability"`
	Inputs     []InputEdge     `json:"inputs" yaml:"inputs"`
	Batch      int             `json:"batch,omitempty" yaml:"batch,omitempty"`
	Optional   bool            `json:"optional,omitempty" yaml:"optional,omitempty"`
	Feedback   *FeedbackPolicy `json:"feedback,omitempty" yaml:"feedback,omitempty"`
	// OnFailure: "abort" (default, deps fail → downstream cancelled) or
	// "continue" (deps may fail without cancelling this stage's dependents).
	OnFailure string `json:"on_failure,omitempty" yaml:"on_failure,omitempty"`
	// Options are per-stage capability option overrides, validated against
	// the capability's option whitelist at compile time (ADR 0010).
	Options map[string]any `json:"options,omitempty" yaml:"options,omitempty"`
	// Execution overrides per-stage scheduling semantics (concurrency/
	// timeout/retry/batch), layered over the capability's execution policy.
	Execution *ExecutionOverride `json:"execution,omitempty" yaml:"execution,omitempty"`
}

// ExecutionOverride carries per-stage scheduling/velocity overrides.
type ExecutionOverride struct {
	Concurrency int     `json:"concurrency,omitempty" yaml:"concurrency,omitempty"`
	QPS         float64 `json:"qps,omitempty" yaml:"qps,omitempty"`
	PPS         int     `json:"pps,omitempty" yaml:"pps,omitempty"`
	Timeout     string  `json:"timeout,omitempty" yaml:"timeout,omitempty"` // duration, e.g. "5m"
	Retry       int     `json:"retry,omitempty" yaml:"retry,omitempty"`
	BatchSize   int     `json:"batch_size,omitempty" yaml:"batch_size,omitempty"`
}

// Template is a named initial stage set for a scan.
type Template struct {
	Name        string          `json:"name" yaml:"name"`
	Title       string          `json:"title,omitempty" yaml:"title,omitempty"`
	Description string          `json:"description,omitempty" yaml:"description,omitempty"`
	Stages      []StageTemplate `json:"stages" yaml:"stages"`
}

var templates = map[string]Template{
	"dns": {
		Name: "dns",
		Stages: []StageTemplate{
			{Name: "resolve", Capability: CapResolve, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_resolve_names"}}},
		},
	},
	// Single-capability pipelines (MCP 单能力工具经同一 planner 物化，architecture §5.4).
	"http_probe": {
		Name: "http_probe",
		Stages: []StageTemplate{
			{Name: "http", Capability: CapHTTPProbe, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_probe_targets"}}},
		},
	},
	"tls_inspect": {
		Name: "tls_inspect",
		Stages: []StageTemplate{
			{Name: "tls", Capability: CapTLSInspect, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_tls_hosts"}}},
		},
	},
	"crawl": {
		Name: "crawl",
		Stages: []StageTemplate{
			{Name: "crawl", Capability: CapCrawl, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_crawl_roots"}}},
		},
	},
	"port_scan": {
		Name: "port_scan",
		Stages: []StageTemplate{
			{Name: "port", Capability: CapPortScan, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_port_targets"}}},
		},
	},
	"service_scan": {
		Name: "service_scan",
		Stages: []StageTemplate{
			{Name: "port", Capability: CapPortScan, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_port_targets"}}},
			{Name: "fingerprint", Capability: CapServiceFP, Inputs: []InputEdge{{From: "port"}}},
			{Name: "http", Capability: CapHTTPProbe, Inputs: []InputEdge{{From: "port", Convert: "port_records_to_probe_targets"}}},
			{Name: "tls", Capability: CapTLSInspect, Inputs: []InputEdge{{From: "port", Convert: "port_records_to_tls_hosts"}}},
		},
	},
	"discovery": {
		Name: "discovery",
		Stages: []StageTemplate{
			{Name: "subdomain", Capability: CapSubdomain, Inputs: []InputEdge{{From: TargetSetSource}}},
			{Name: "resolve", Capability: CapResolve, Inputs: []InputEdge{{From: "subdomain", Convert: "subdomain_records_to_resolve_names"}}},
			{Name: "asn", Capability: CapASNResolve, Optional: true, Inputs: []InputEdge{{From: "resolve", Convert: "resolve_records_to_asn_targets"}}},
		},
	},
	"web_discovery": {
		Name: "web_discovery",
		Stages: []StageTemplate{
			{Name: "http", Capability: CapHTTPProbe, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_probe_targets"}}},
			{Name: "tls", Capability: CapTLSInspect, Inputs: []InputEdge{{From: "http", Convert: "probe_records_to_tls_hosts"}}},
			{Name: "crawl", Capability: CapCrawl, Optional: true, Inputs: []InputEdge{{From: "http", Convert: "probe_records_to_crawl_roots"}}},
		},
	},
	"api_discovery": {
		Name: "api_discovery",
		Stages: []StageTemplate{
			{Name: "crawl", Capability: CapCrawl, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_crawl_roots"}}},
			{Name: "api", Capability: CapAPIExtract, Inputs: []InputEdge{{From: "crawl"}}},
		},
	},
	"full_recon": {
		Name: "full_recon",
		Stages: []StageTemplate{
			{Name: "subdomain", Capability: CapSubdomain, Inputs: []InputEdge{{From: TargetSetSource}}},
			{Name: "resolve", Capability: CapResolve,
				Inputs: []InputEdge{
					{From: "subdomain", Convert: "subdomain_records_to_resolve_names"},
					{From: "tls", Convert: "tls_records_to_resolve_names", Feedback: true},
				},
				Feedback: &FeedbackPolicy{Enabled: true, MaxRounds: 2, Budget: 5000}},
			{Name: "port", Capability: CapPortScan, Inputs: []InputEdge{{From: "resolve", Convert: "resolve_records_to_port_targets"}}},
			{Name: "fingerprint", Capability: CapServiceFP, Inputs: []InputEdge{{From: "port"}}},
			{Name: "http", Capability: CapHTTPProbe, Inputs: []InputEdge{{From: "port", Convert: "port_records_to_probe_targets"}}},
			{Name: "tls", Capability: CapTLSInspect, Inputs: []InputEdge{{From: "port", Convert: "port_records_to_tls_hosts"}}},
			{Name: "crawl", Capability: CapCrawl, Optional: true, Inputs: []InputEdge{{From: "http", Convert: "probe_records_to_crawl_roots"}}},
			{Name: "capture", Capability: CapTrafficCapture, Optional: true, Inputs: []InputEdge{
				// Optional = failure tolerated by dependents; the stage is
				// INERT by default (capability gate) — enable per scan via
				// override capability.capture.enabled=true (批次 B).
				{From: "http", Convert: "probe_records_to_crawl_roots"},
			}},
			{Name: "api", Capability: CapAPIExtract, Optional: true, Inputs: []InputEdge{
				{From: "crawl"},
				{From: "capture"},
			}},
		},
	},
	"traffic_api": {
		Name: "traffic_api",
		Stages: []StageTemplate{
			{Name: "http", Capability: CapHTTPProbe, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_probe_targets"}}},
			{Name: "capture", Capability: CapTrafficCapture, Options: map[string]any{"enabled": true}, Inputs: []InputEdge{
				{From: "http", Convert: "probe_records_to_crawl_roots"},
			}},
			{Name: "api", Capability: CapAPIExtract, Inputs: []InputEdge{{From: "capture"}}},
		},
	},
	"vulnerability_scan": {
		Name: "vulnerability_scan",
		Stages: []StageTemplate{
			{Name: "vuln", Capability: CapVulnScan, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_vuln_targets"}}},
		},
	},
	"fuzz": {
		Name: "fuzz",
		Stages: []StageTemplate{
			{Name: "fuzz", Capability: CapFuzz, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_fuzz_roots"}}},
		},
	},
}

// TemplateByName returns a built-in pipeline template by name.
func TemplateByName(name string) (Template, bool) {
	t, ok := templates[name]
	return t, ok
}

// TemplateNames lists the built-in template names.
func TemplateNames() []string {
	out := make([]string, 0, len(templates))
	for name := range templates {
		out = append(out, name)
	}
	return out
}

// ValidateTemplate checks capabilities, converters and edge kind compatibility.
// Feedback edges may reference stages declared later in the template.
func ValidateTemplate(t Template) error {
	if t.Name == "" {
		return fmt.Errorf("template has no name")
	}
	seen := make(map[string]bool, len(t.Stages))
	all := make(map[string]bool, len(t.Stages))
	for _, st := range t.Stages {
		if st.Name == "" {
			return fmt.Errorf("template %q: stage with empty name", t.Name)
		}
		if all[st.Name] {
			return fmt.Errorf("template %q: duplicate stage %q", t.Name, st.Name)
		}
		all[st.Name] = true
	}
	for _, st := range t.Stages {
		info, ok := Capability(st.Capability)
		if !ok {
			return fmt.Errorf("template %q stage %q: unknown capability %q", t.Name, st.Name, st.Capability)
		}
		if len(st.Inputs) == 0 {
			return fmt.Errorf("template %q stage %q: no inputs", t.Name, st.Name)
		}
		hasFeedbackEdge := false
		for _, e := range st.Inputs {
			if e.Feedback {
				hasFeedbackEdge = true
			} else if e.From != TargetSetSource && !seen[e.From] {
				return fmt.Errorf("template %q stage %q: input from %q is not an upstream stage", t.Name, st.Name, e.From)
			}
			fromKind, err := sourceKind(t, e.From, seen, all)
			if err != nil {
				return fmt.Errorf("template %q stage %q: %w", t.Name, st.Name, err)
			}
			if e.Convert == "" {
				if fromKind != info.Contract.Input {
					return fmt.Errorf("template %q stage %q: input kind mismatch (%s vs %s), need a converter",
						t.Name, st.Name, fromKind, info.Contract.Input)
				}
				continue
			}
			cv, ok := ConverterByName(e.Convert)
			if !ok {
				return fmt.Errorf("template %q stage %q: unknown converter %q", t.Name, st.Name, e.Convert)
			}
			if cv.From != fromKind {
				return fmt.Errorf("template %q stage %q: converter %q from %s, want %s",
					t.Name, st.Name, e.Convert, cv.From, fromKind)
			}
			if cv.To != info.Contract.Input {
				return fmt.Errorf("template %q stage %q: converter %q to %s, want %s",
					t.Name, st.Name, e.Convert, cv.To, info.Contract.Input)
			}
		}
		if st.Feedback != nil && st.Feedback.Enabled && !hasFeedbackEdge {
			return fmt.Errorf("template %q stage %q: feedback enabled but no feedback edge", t.Name, st.Name)
		}
		if hasFeedbackEdge && (st.Feedback == nil || !st.Feedback.Enabled) {
			return fmt.Errorf("template %q stage %q: feedback edge without feedback policy", t.Name, st.Name)
		}
		seen[st.Name] = true
	}
	return nil
}

// sourceKind resolves the record kind a source produces. Feedback edges may
// reference stages not yet seen (forward reference), validated against all.
func sourceKind(t Template, from string, seen, all map[string]bool) (InputKind, error) {
	if from == TargetSetSource {
		return InputTargets, nil
	}
	if !seen[from] {
		if !all[from] {
			return "", fmt.Errorf("input from %q is not a stage of the template", from)
		}
		// Forward reference: only legal on a feedback edge (checked by caller
		// via hasFeedbackEdge; the kind still must resolve).
		for _, st := range t.Stages {
			if st.Name != from {
				continue
			}
			info, _ := Capability(st.Capability)
			if info.Contract.Output == "" {
				return "", fmt.Errorf("upstream stage %q produces no record output", from)
			}
			return info.Contract.Output, nil
		}
		return "", fmt.Errorf("unknown input source %q", from)
	}
	for _, st := range t.Stages {
		if st.Name != from {
			continue
		}
		info, _ := Capability(st.Capability)
		if info.Contract.Output == "" {
			return "", fmt.Errorf("upstream stage %q produces no record output", from)
		}
		return info.Contract.Output, nil
	}
	return "", fmt.Errorf("unknown input source %q", from)
}
