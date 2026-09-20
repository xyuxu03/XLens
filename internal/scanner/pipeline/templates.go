package pipeline

import "fmt"

// TargetSetSource is the pseudo-stage name for the scan's target set.
const TargetSetSource = "target_set"

// FeedbackPolicy controls an optional feedback loop on a stage.
type FeedbackPolicy struct {
	Enabled   bool
	MaxRounds int
	Budget    int
}

// InputEdge connects a stage input to a source (the target set or an upstream
// stage) through an explicit converter. An empty Convert means identity, which
// requires the source record kind to equal the capability's input kind.
type InputEdge struct {
	From    string
	Convert string
}

// StageTemplate is one node of a pipeline template.
type StageTemplate struct {
	Name       string
	Capability string
	Inputs     []InputEdge
	Batch      int
	Optional   bool
	Feedback   *FeedbackPolicy
}

// Template is a named initial stage set for a scan.
type Template struct {
	Name   string
	Stages []StageTemplate
}

var templates = map[string]Template{
	"dns": {
		Name: "dns",
		Stages: []StageTemplate{
			{Name: "resolve", Capability: CapResolve, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_resolve_names"}}},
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
			{Name: "resolve", Capability: CapResolve, Inputs: []InputEdge{{From: "subdomain", Convert: "subdomain_records_to_resolve_names"}}},
			{Name: "port", Capability: CapPortScan, Inputs: []InputEdge{{From: "resolve", Convert: "resolve_records_to_port_targets"}}},
			{Name: "http", Capability: CapHTTPProbe, Inputs: []InputEdge{{From: "port", Convert: "port_records_to_probe_targets"}}},
			{Name: "tls", Capability: CapTLSInspect, Inputs: []InputEdge{{From: "port", Convert: "port_records_to_tls_hosts"}}},
			{Name: "crawl", Capability: CapCrawl, Optional: true, Inputs: []InputEdge{{From: "http", Convert: "probe_records_to_crawl_roots"}}},
			{Name: "api", Capability: CapAPIExtract, Optional: true, Inputs: []InputEdge{{From: "crawl"}}},
		},
	},
	"vulnerability_scan": {
		Name: "vulnerability_scan",
		Stages: []StageTemplate{
			{Name: "vuln", Capability: CapVulnScan, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_vuln_targets"}}},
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
func ValidateTemplate(t Template) error {
	if t.Name == "" {
		return fmt.Errorf("template has no name")
	}
	seen := make(map[string]bool, len(t.Stages))
	for _, st := range t.Stages {
		if st.Name == "" {
			return fmt.Errorf("template %q: stage with empty name", t.Name)
		}
		if seen[st.Name] {
			return fmt.Errorf("template %q: duplicate stage %q", t.Name, st.Name)
		}
		info, ok := Capability(st.Capability)
		if !ok {
			return fmt.Errorf("template %q stage %q: unknown capability %q", t.Name, st.Name, st.Capability)
		}
		if len(st.Inputs) == 0 {
			return fmt.Errorf("template %q stage %q: no inputs", t.Name, st.Name)
		}
		for _, e := range st.Inputs {
			fromKind, err := sourceKind(t, e.From, seen)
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

func sourceKind(t Template, from string, seen map[string]bool) (InputKind, error) {
	if from == TargetSetSource {
		return InputTargets, nil
	}
	if !seen[from] {
		return "", fmt.Errorf("input from %q is not an upstream stage", from)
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
