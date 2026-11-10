package pipeline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// SpecVersion is the current pipeline spec schema version.
const SpecVersion = 1

// OnFailure policies per stage (abort = current semantics; continue = the
// stage's dependents run with whatever its outputs are).
const (
	OnFailureAbort    = "abort"
	OnFailureContinue = "continue"
)

// Parameter declares a user-facing variable for a pipeline (ADR 0010). Values
// are bound only into whitelisted option fields via `${{name}}` — never into
// free-form text, keeping the spec free of injection surface.
type Parameter struct {
	Name    string   `json:"name" yaml:"name"`
	Type    string   `json:"type" yaml:"type"` // string|number|bool
	Default any      `json:"default,omitempty" yaml:"default,omitempty"`
	Min     *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Max     *float64 `json:"max,omitempty" yaml:"max,omitempty"`
}

// Spec is the declarative, serializable pipeline definition (ADR 0010): the
// single document a human edits and an agent generates.
type Spec struct {
	SchemaVersion int         `json:"schema_version" yaml:"schema_version"`
	Name          string      `json:"name" yaml:"name"`
	Title         string      `json:"title,omitempty" yaml:"title,omitempty"`
	Description   string      `json:"description,omitempty" yaml:"description,omitempty"`
	Parameters    []Parameter `json:"parameters,omitempty" yaml:"parameters,omitempty"`
	// Vars supplies run-time values for declared parameters (type/min/max
	// checked against the declaration).
	Vars   map[string]any `json:"vars,omitempty" yaml:"vars,omitempty"`
	Stages []StageSpec    `json:"stages" yaml:"stages"`
}

// StageSpec is one stage of the spec.
type StageSpec struct {
	Name       string             `json:"name" yaml:"name"`
	Capability string             `json:"capability" yaml:"capability"`
	Inputs     []InputEdge        `json:"inputs" yaml:"inputs"`
	Optional   bool               `json:"optional,omitempty" yaml:"optional,omitempty"`
	OnFailure  string             `json:"on_failure,omitempty" yaml:"on_failure,omitempty"`
	Batch      int                `json:"batch,omitempty" yaml:"batch,omitempty"`
	Feedback   *FeedbackPolicy    `json:"feedback,omitempty" yaml:"feedback,omitempty"`
	Options    map[string]any     `json:"options,omitempty" yaml:"options,omitempty"`
	Execution  *ExecutionOverride `json:"execution,omitempty" yaml:"execution,omitempty"`
}

// Diagnostic is a structured compile finding (human + agent actionable).
type Diagnostic struct {
	Severity   string   `json:"severity"` // error|warning
	Code       string   `json:"code"`
	Stage      string   `json:"stage,omitempty"`
	Field      string   `json:"field,omitempty"`
	Message    string   `json:"message"`
	Candidates []string `json:"candidates,omitempty"`
}

// CompileResult carries the compiled template and all diagnostics.
type CompileResult struct {
	Template    Template     `json:"template"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// OK reports whether compilation produced no error diagnostics.
func (r CompileResult) OK() bool {
	for _, d := range r.Diagnostics {
		if d.Severity == "error" {
			return false
		}
	}
	return true
}

// DecodeSpecJSON strictly decodes a JSON spec (unknown fields rejected).
func DecodeSpecJSON(b []byte) (Spec, error) {
	var s Spec
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Spec{}, err
	}
	return s, nil
}

// DecodeSpecYAML strictly decodes a YAML spec (unknown fields rejected).
func DecodeSpecYAML(b []byte) (Spec, error) {
	var s Spec
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return Spec{}, err
	}
	return s, nil
}

// EncodeSpecYAML serializes a spec for export/review.
func EncodeSpecYAML(s Spec) ([]byte, error) {
	return yaml.Marshal(s)
}

var paramRef = regexp.MustCompile(`\$\{\{\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*\}\}`)

// Compile turns a Spec into a validated executable Template. Diagnostics are
// structured: unknown names carry candidate suggestions, kind mismatches carry
// the valid converter names, so humans and agents can self-correct.
func Compile(spec Spec) CompileResult {
	var diags []Diagnostic
	diag := func(sev, code, stage, field, msg string, candidates ...string) {
		diags = append(diags, Diagnostic{Severity: sev, Code: code, Stage: stage, Field: field, Message: msg, Candidates: candidates})
	}

	// 1. Schema version.
	if spec.SchemaVersion != 0 && spec.SchemaVersion != SpecVersion {
		diag("error", "schema_version", "", "schema_version",
			fmt.Sprintf("unsupported schema_version %d (supported: %d)", spec.SchemaVersion, SpecVersion))
	}
	// 2. Name.
	if strings.TrimSpace(spec.Name) == "" {
		diag("error", "name", "", "name", "pipeline name is required")
	}
	// 3. Parameters.
	vars, vdiags := resolveVars(spec)
	diags = append(diags, vdiags...)
	// 4. Stages.
	if len(spec.Stages) == 0 {
		diag("error", "stages", "", "stages", "pipeline has no stages")
	}
	t := Template{Name: spec.Name, Title: spec.Title, Description: spec.Description}
	capOf := make(map[string]string, len(spec.Stages))
	seen := make(map[string]bool, len(spec.Stages))
	for i := range spec.Stages {
		ss := spec.Stages[i]
		if strings.TrimSpace(ss.Name) == "" {
			diag("error", "stage_name", "", "stages", "stage with empty name")
			continue
		}
		if seen[ss.Name] {
			diag("error", "stage_name", ss.Name, "name", fmt.Sprintf("duplicate stage %q", ss.Name))
			continue
		}
		seen[ss.Name] = true
		info, ok := Capability(ss.Capability)
		if !ok {
			diag("error", "capability", ss.Name, "capability",
				fmt.Sprintf("unknown capability %q", ss.Capability), closest(ss.Capability, CapabilityNames())...)
			continue
		}
		if info.Phase != 1 {
			diag("error", "capability", ss.Name, "capability",
				fmt.Sprintf("capability %q is reserved (phase %d) and not executable", ss.Capability, info.Phase))
			continue
		}
		if ss.OnFailure != "" && ss.OnFailure != OnFailureAbort && ss.OnFailure != OnFailureContinue {
			diag("error", "on_failure", ss.Name, "on_failure",
				fmt.Sprintf("invalid on_failure %q", ss.OnFailure), OnFailureAbort, OnFailureContinue)
		}
		if len(ss.Inputs) == 0 {
			diag("error", "inputs", ss.Name, "inputs", "stage has no inputs")
		}
		if ss.Feedback != nil {
			if ss.Feedback.MaxRounds < 0 || ss.Feedback.Budget < 0 {
				diag("error", "feedback", ss.Name, "feedback", "max_rounds/budget must be >= 0")
			}
		}
		if ss.Execution != nil {
			diags = append(diags, validateExecution(ss.Execution, ss.Name)...)
		}
		// Option substitution + whitelist validation.
		opts := substituteOptions(ss.Options, vars, ss.Name, &diags)
		for _, d := range ValidateOptions(ss.Capability, opts) {
			d.Stage = ss.Name
			diags = append(diags, d)
		}
		capOf[ss.Name] = ss.Capability

		st := StageTemplate{
			Name: ss.Name, Capability: ss.Capability, Batch: ss.Batch, Optional: ss.Optional,
			Feedback: ss.Feedback, OnFailure: ss.OnFailure, Options: opts, Execution: ss.Execution,
			Inputs: append([]InputEdge(nil), ss.Inputs...),
		}
		t.Stages = append(t.Stages, st)
	}
	if hasError(diags) {
		return CompileResult{Template: t, Diagnostics: diags}
	}

	// 5. Edge kinds + converter inference (auto-fill when unambiguous).
	capName := func(stage string) string { return capOf[stage] }
	for si := range t.Stages {
		st := &t.Stages[si]
		info, _ := Capability(st.Capability)
		for ei := range st.Inputs {
			e := &st.Inputs[ei]
			if strings.TrimSpace(e.From) == "" {
				diag("error", "input_from", st.Name, "inputs", "input edge has empty from")
				continue
			}
			fromKind, err := edgeFromKind(e.From, capName)
			if err != nil {
				diag("error", "input_from", st.Name, "inputs", err.Error())
				continue
			}
			if e.Convert == "" {
				if fromKind == info.Contract.Input {
					continue
				}
				cands := ConvertersFor(fromKind, info.Contract.Input)
				switch {
				case len(cands) == 1:
					e.Convert = cands[0] // auto-infer
				case len(cands) > 1 && fromKind == InputTargets && info.Contract.Input == InputProbeTargets:
					// Preserve the historical general target converter for existing
					// specs. Fixed recipes explicitly select targets_to_probe_urls
					// when they need URL-only inputs.
					e.Convert = "targets_to_probe_targets"
				case len(cands) > 1:
					diag("error", "converter", st.Name, "inputs",
						fmt.Sprintf("input kind mismatch (%s vs %s); pick a converter", fromKind, info.Contract.Input), cands...)
				default:
					diag("error", "converter", st.Name, "inputs",
						fmt.Sprintf("input kind mismatch (%s vs %s); no converter connects them", fromKind, info.Contract.Input))
				}
				continue
			}
			cv, ok := ConverterByName(e.Convert)
			if !ok {
				diag("error", "converter", st.Name, "inputs",
					fmt.Sprintf("unknown converter %q", e.Convert), closest(e.Convert, ConverterNames())...)
				continue
			}
			if cv.From != fromKind || cv.To != info.Contract.Input {
				diag("error", "converter", st.Name, "inputs",
					fmt.Sprintf("converter %q is %s→%s, need %s→%s", e.Convert, cv.From, cv.To, fromKind, info.Contract.Input),
					ConvertersFor(fromKind, info.Contract.Input)...)
			}
		}
	}
	if hasError(diags) {
		return CompileResult{Template: t, Diagnostics: diags}
	}

	// 6. Final structural validation (ordering, feedback pairing, cycles).
	if err := ValidateTemplate(t); err != nil {
		diag("error", "template", "", "", err.Error())
	}
	sort.SliceStable(diags, func(i, j int) bool {
		if diags[i].Stage != diags[j].Stage {
			return diags[i].Stage < diags[j].Stage
		}
		return diags[i].Code < diags[j].Code
	})
	return CompileResult{Template: t, Diagnostics: diags}
}

func hasError(diags []Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == "error" {
			return true
		}
	}
	return false
}

// edgeFromKind resolves the record kind a source produces for compile-time
// edge checking (all stages are known up-front, so forward references resolve).
func edgeFromKind(from string, capName func(string) string) (InputKind, error) {
	if from == TargetSetSource {
		return InputTargets, nil
	}
	cap := capName(from)
	if cap == "" {
		return "", fmt.Errorf("input from %q is not a stage of the pipeline", from)
	}
	info, _ := Capability(cap)
	if info.Contract.Output == "" {
		return "", fmt.Errorf("upstream stage %q (%s) produces no record output", from, cap)
	}
	return info.Contract.Output, nil
}

// resolveVars validates parameters and computes the effective variable map
// (declared defaults overridden by spec.Vars, both type/min/max-checked).
func resolveVars(spec Spec) (map[string]any, []Diagnostic) {
	var diags []Diagnostic
	decls := make(map[string]Parameter, len(spec.Parameters))
	vars := make(map[string]any, len(spec.Parameters))
	for _, p := range spec.Parameters {
		if p.Name == "" {
			diags = append(diags, Diagnostic{Severity: "error", Code: "param", Field: "parameters", Message: "parameter with empty name"})
			continue
		}
		if _, dup := decls[p.Name]; dup {
			diags = append(diags, Diagnostic{Severity: "error", Code: "param", Field: "parameters." + p.Name, Message: "duplicate parameter"})
			continue
		}
		if p.Type != "string" && p.Type != "number" && p.Type != "bool" {
			diags = append(diags, Diagnostic{Severity: "error", Code: "param_type", Field: "parameters." + p.Name,
				Message: fmt.Sprintf("invalid type %q", p.Type), Candidates: []string{"string", "number", "bool"}})
		}
		decls[p.Name] = p
		if p.Default != nil {
			vars[p.Name] = p.Default
		}
	}
	for k, v := range spec.Vars {
		p, ok := decls[k]
		if !ok {
			diags = append(diags, Diagnostic{Severity: "error", Code: "var", Field: "vars." + k,
				Message: fmt.Sprintf("unknown parameter %q", k)})
			continue
		}
		if d := checkParamValue(p, v); d != nil {
			diags = append(diags, *d)
		} else {
			vars[k] = v
		}
	}
	for k, p := range decls {
		if _, ok := vars[k]; !ok {
			diags = append(diags, Diagnostic{Severity: "error", Code: "var", Field: "vars." + k,
				Message: fmt.Sprintf("parameter %q has no default and no value", k)})
		}
		_ = p
	}
	return vars, diags
}

func checkParamValue(p Parameter, v any) *Diagnostic {
	d := &Diagnostic{Severity: "error", Code: "param_type", Field: "vars." + p.Name}
	switch p.Type {
	case "string":
		if _, ok := v.(string); !ok {
			d.Message = "expected string"
			return d
		}
	case "bool":
		if _, ok := v.(bool); !ok {
			d.Message = "expected bool"
			return d
		}
	case "number":
		f, ok := toFloat(v)
		if !ok {
			d.Message = "expected number"
			return d
		}
		if p.Min != nil && f < *p.Min {
			d.Code = "param_range"
			d.Message = fmt.Sprintf("below min %v", *p.Min)
			return d
		}
		if p.Max != nil && f > *p.Max {
			d.Code = "param_range"
			d.Message = fmt.Sprintf("above max %v", *p.Max)
			return d
		}
	}
	return nil
}

// substituteOptions resolves `${{name}}` references in option string values
// against the effective vars (whole-string refs keep the native type).
func substituteOptions(opts map[string]any, vars map[string]any, stage string, diags *[]Diagnostic) map[string]any {
	if len(opts) == 0 {
		return opts
	}
	out := make(map[string]any, len(opts))
	for k, v := range opts {
		s, ok := v.(string)
		if !ok {
			out[k] = v
			continue
		}
		m := paramRef.FindStringSubmatchIndex(s)
		if m == nil {
			out[k] = v
			continue
		}
		name := s[m[2]:m[3]]
		val, ok := vars[name]
		if !ok {
			*diags = append(*diags, Diagnostic{Severity: "error", Code: "param", Stage: stage, Field: "options." + k,
				Message: fmt.Sprintf("unknown parameter reference %q", name)})
			out[k] = v
			continue
		}
		if m[0] == 0 && m[1] == len(s) {
			out[k] = val // whole-string: preserve native type
			continue
		}
		out[k] = paramRef.ReplaceAllString(s, paramString(val))
	}
	return out
}

func paramString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

// validateExecution checks per-stage execution overrides.
func validateExecution(e *ExecutionOverride, stage string) []Diagnostic {
	var diags []Diagnostic
	d := func(field, msg string) {
		diags = append(diags, Diagnostic{Severity: "error", Code: "execution", Stage: stage, Field: "execution." + field, Message: msg})
	}
	if e.Concurrency < 0 {
		d("concurrency", "must be >= 0")
	}
	if e.QPS < 0 {
		d("qps", "must be >= 0")
	}
	if e.PPS < 0 {
		d("pps", "must be >= 0")
	}
	if e.Retry < 0 {
		d("retry", "must be >= 0")
	}
	if e.BatchSize < 0 {
		d("batch_size", "must be >= 0")
	}
	if e.Timeout != "" {
		if _, err := time.ParseDuration(e.Timeout); err != nil {
			d("timeout", "invalid duration (e.g. 30s, 5m)")
		}
	}
	return diags
}
