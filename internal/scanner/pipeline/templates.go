package pipeline

import "fmt"

// TargetSetSource is the pseudo-stage name for the scan's target set.
const TargetSetSource = "target_set"

// InputEdge connects a stage input to a source (the target set or an upstream
// stage) through an explicit converter. An empty Convert means identity, which
// requires the source record kind to equal the capability's input kind.
type InputEdge struct {
	From    string `json:"from" yaml:"from"`
	Convert string `json:"convert,omitempty" yaml:"convert,omitempty"`
}

// OnFailure policies per stage (abort = current semantics; continue = the
// stage's dependents run with whatever its outputs are). The constants live
// next to the StageTemplate field they annotate.
const (
	OnFailureAbort    = "abort"
	OnFailureContinue = "continue"
)

// StageTemplate is one node of a pipeline template.
type StageTemplate struct {
	Name       string      `json:"name" yaml:"name"`
	Capability string      `json:"capability" yaml:"capability"`
	Inputs     []InputEdge `json:"inputs" yaml:"inputs"`
	Batch      int         `json:"batch,omitempty" yaml:"batch,omitempty"`
	Optional   bool        `json:"optional,omitempty" yaml:"optional,omitempty"`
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
	"subdomain_enum": {
		Name: "subdomain_enum",
		Stages: []StageTemplate{
			{Name: "subdomain", Capability: CapSubdomain, Inputs: []InputEdge{{From: TargetSetSource}}},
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
	// runtime_crawl is the optional browser-backed complement to katana's
	// standard crawler. It shares the typed crawl record/reducer path but has
	// its own capability identity for coverage and deployment gating.
	"runtime_crawl": {
		Name: "runtime_crawl",
		Stages: []StageTemplate{
			{Name: "runtime", Capability: CapRuntimeCrawl, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_crawl_roots"}}},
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
			// brute is opt-in: Optional (auto-skipped when no executor is
			// wired) and additionally gated by the per-scan policy
			// (capability.bruteforce.enabled) plus the non-empty weak-password
			// dictionary inside the executor.
			{Name: "brute", Capability: CapBrute, Optional: true,
				Inputs: []InputEdge{{From: "fingerprint", Convert: "service_records_to_brute_targets"}}},
			{Name: "http", Capability: CapHTTPProbe, Inputs: []InputEdge{{From: "port", Convert: "port_records_to_probe_targets"}}},
			{Name: "tls", Capability: CapTLSInspect, Inputs: []InputEdge{{From: "port", Convert: "port_records_to_tls_hosts"}}},
		},
	},
	// weak_password is the focused weak-password pipeline: port discovery →
	// service fingerprinting → optional credential brute on the identified
	// services. Same brute gating as the service_scan stage.
	"weak_password": {
		Name:        "weak_password",
		Title:       "Weak password",
		Description: "Discover open ports, fingerprint the services and brute-force them with the platform weak-password dictionary.",
		Stages: []StageTemplate{
			{Name: "port", Capability: CapPortScan, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_port_targets"}}},
			{Name: "fingerprint", Capability: CapServiceFP, Inputs: []InputEdge{{From: "port"}}},
			{Name: "brute", Capability: CapBrute, Optional: true,
				Inputs: []InputEdge{{From: "fingerprint", Convert: "service_records_to_brute_targets"}}},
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
	// api_extract is the deterministic on-demand JS/API collection pipeline:
	// explicit URL targets become crawl records directly, with no discovery or
	// crawl stage and no second execution chain. secrets=false keeps secret
	// mining owned by sensitive_scan.
	"api_extract": {
		Name:        "api_extract",
		Title:       "API extraction",
		Description: "Collect endpoints and JavaScript documents from explicit URL targets without discovery.",
		Stages: []StageTemplate{{
			Name: "api", Capability: CapAPIExtract,
			Inputs:  []InputEdge{{From: TargetSetSource, Convert: "targets_to_crawl_records"}},
			Options: map[string]any{"secrets": false},
		}},
	},
	// page_watch is the runner-internal fixed pipeline: the page-watch
	// scheduler creates these scans through scan.ScanService (never a
	// second execution path) with the watch URL as the sole target. The
	// identity TargetSetSource edge keeps the URL exactly as the watch
	// normalized it — no discovery, probe or crawl stage intervenes. It is
	// deliberately NOT part of any discovery strategy.
	"page_watch": {
		Name:        "page_watch",
		Title:       "Page watch",
		Description: "Fetch the original target URLs through the guarded client and record them into the page-watch history (runner-internal).",
		Stages: []StageTemplate{
			{Name: "page_fetch", Capability: CapPageFetch, Inputs: []InputEdge{{From: TargetSetSource}}},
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
// Every input must come from the target set or an already-declared stage.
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
		for _, e := range st.Inputs {
			if e.From != TargetSetSource && !seen[e.From] {
				return fmt.Errorf("template %q stage %q: input from %q is not an upstream stage", t.Name, st.Name, e.From)
			}
			fromKind, err := sourceKind(t, e.From)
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
		seen[st.Name] = true
	}
	return nil
}

// sourceKind resolves the record kind a source produces.
func sourceKind(t Template, from string) (InputKind, error) {
	if from == TargetSetSource {
		return InputTargets, nil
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
