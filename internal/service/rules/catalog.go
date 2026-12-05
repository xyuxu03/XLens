package rules

import (
	"sort"

	"github.com/xyuxu/xlens/internal/discovery"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// productPipelines is the product-visible pipeline surface: the fixed
// single-capability templates plus the page_watch watch pipeline. The legacy
// multi-stage templates (full_recon, discovery, web_discovery,
// api_discovery, api_discovery_full) are deleted — recon strategy scans
// compile their fixed recipes internally (see internal/recon). The map stays
// as a gate: a template added to the registry later is NOT a product entry
// point until it is listed here.
var productPipelines = map[string]bool{
	"dns":                true,
	"subdomain_enum":     true,
	"http_probe":         true,
	"tls_inspect":        true,
	"crawl":              true,
	"runtime_crawl":      true,
	"port_scan":          true,
	"service_scan":       true,
	"weak_password":      true,
	"vulnerability_scan": true,
	"fuzz":               true,
	"api_extract":        true,
	"page_watch":         true,
}

// IsProductPipeline reports whether name names a pipeline template that is
// a product entry point (the fixed single-capability templates plus
// page_watch). Deleted legacy names answer false at both gates (here and at
// pipeline.TemplateByName); they are not creatable under any spelling.
func IsProductPipeline(name string) bool { return productPipelines[name] }

// ListPipelines returns the product-visible built-in pipeline templates with
// their stages.
func ListPipelines() []PipelineInfo {
	names := pipeline.TemplateNames()
	sort.Strings(names)
	out := make([]PipelineInfo, 0, len(names))
	for _, n := range names {
		if !productPipelines[n] {
			continue
		}
		t, _ := pipeline.TemplateByName(n)
		stages := make([]StageInfo, 0, len(t.Stages))
		for _, st := range t.Stages {
			stages = append(stages, StageInfo{
				Name:       st.Name,
				Capability: st.Capability,
				Optional:   st.Optional,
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

// PresetExecInfo is one capability's execution numbers inside a preset.
type PresetExecInfo struct {
	Concurrency int     `json:"concurrency"`
	QPS         float64 `json:"qps"`
	PPS         int     `json:"pps"`
}

// PresetDetail is the console-facing description of one velocity preset.
type PresetDetail struct {
	Name      string                    `json:"name"`
	Execution map[string]PresetExecInfo `json:"execution"`
}

// ListPresetDetails returns the built-in velocity presets with their real
// per-capability numbers. The console shows these directly so the three
// presets are visibly different instead of three empty-looking 0 inputs.
// The "custom" placeholder is excluded: it has no curated execution values.
func ListPresetDetails() []PresetDetail {
	names := policy.PresetNames()
	out := make([]PresetDetail, 0, len(names))
	for _, name := range names {
		if name == policy.PresetCustom {
			continue
		}
		p, err := policy.Preset(name)
		if err != nil {
			continue
		}
		exec := make(map[string]PresetExecInfo, len(p.Execution))
		for capability, e := range p.Execution {
			exec[capability] = PresetExecInfo{Concurrency: e.Concurrency, QPS: e.QPS, PPS: e.PPS}
		}
		out = append(out, PresetDetail{Name: name, Execution: exec})
	}
	return out
}
