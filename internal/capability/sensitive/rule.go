package sensitive

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/xyuxu/xlens/internal/extract"
)

// RuleSpec is the user-facing shape of one rule — the input to
// Config.CustomRules (and the target LoadYAMLDetectors compiles into).
type RuleSpec struct {
	// ID is the stable rule identifier (also the score-secret kind).
	// Pattern: identifier rune first, then identifier/._- only, ≤64 bytes.
	ID string `json:"id" yaml:"id"`
	// Name is the human-facing title, 1..128 bytes.
	Name string `json:"name" yaml:"name"`
	// Pattern is the RE2 expression. Go's regexp package is RE2: linear
	// time, no catastrophic backtracking. Patterns that can match the
	// empty string are rejected — they would explode the finding count.
	Pattern string `json:"pattern" yaml:"pattern"`
	// Keywords are lowercase literals every match is guaranteed to contain;
	// they drive the Aho-Corasick prefilter. Empty (or omitted) means the
	// rule always takes the full-scan path.
	Keywords []string `json:"keywords,omitempty" yaml:"keywords,omitempty"`
	// Severity is one of info|low|medium|high|critical; empty → medium.
	Severity string `json:"severity,omitempty" yaml:"severity,omitempty"`
	// Description is a short operator-facing sentence, ≤512 bytes.
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	// ValueGroup selects the capture group holding the secret value:
	//   0  = the whole match;
	//   n  = capture group n (1-based; must exist);
	//   -1 = last non-empty capture group (the built-in convention).
	// 0 is the zero-value default for YAML rules without an explicit group.
	ValueGroup int `json:"value_group,omitempty" yaml:"value_group,omitempty"`
	// Enabled toggles the rule; defaults true when nil.
	Enabled *bool `json:"enabled,omitempty" yaml:"enabled,omitempty"`
}

// enabledOrDefault resolves the tri-state enabled flag.
func (r RuleSpec) enabledOrDefault() bool {
	if r.Enabled == nil {
		return true
	}
	return *r.Enabled
}

// RuleInfo is the read-only rule view the engine exposes for management
// surfaces (a future console rule editor renders this list; it never carries
// compiled state or raw matches).
type RuleInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Severity    string   `json:"severity"`
	Description string   `json:"description"`
	Keywords    []string `json:"keywords"`
	ValueGroup  int      `json:"value_group"`
	Source      string   `json:"source"`
}

// compiledRule is the immutable compiled snapshot of one RuleSpec plus the
// source it came from. Builtin rules keep the extract catalog's
// last-non-empty-group convention (ValueGroup = -1) so both consumers
// extract byte-identical values from the same match.
type compiledRule struct {
	RuleSpec
	re     *regexp.Regexp
	source string
}

// valueFrom extracts the secret from one regex match window.
func (c *compiledRule) valueFrom(window string, m []int) string {
	var raw string
	switch {
	case c.ValueGroup == -1:
		// last non-empty capture group (extract convention)
		for gi := len(m)/2 - 1; gi >= 1; gi-- {
			if m[gi*2] >= 0 {
				raw = window[m[gi*2]:m[gi*2+1]]
				break
			}
		}
		if raw == "" {
			raw = window[m[0]:m[1]]
		}
	case c.ValueGroup == 0:
		raw = window[m[0]:m[1]]
	default:
		lo, hi := m[c.ValueGroup*2], m[c.ValueGroup*2+1]
		if lo < 0 || hi < lo {
			return ""
		}
		raw = window[lo:hi]
	}
	return strings.TrimSpace(raw)
}

var ruleIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// maxKeywordsPerRule / maxKeywordsTotal bound the automaton dictionary.
const (
	maxKeywordsPerRule = 32
	maxKeywordBytes    = 64
)

// validateRuleSpec checks one draft rule against the engine limits and
// returns the normalized spec (keywords lowercased, defaults filled).
func validateRuleSpec(spec RuleSpec, limits Limits) (RuleSpec, error) {
	spec.ID = strings.TrimSpace(spec.ID)
	if !ruleIDPattern.MatchString(spec.ID) {
		return spec, fmt.Errorf("rule id %q must match [a-zA-Z0-9][a-zA-Z0-9._-]{0,63}", spec.ID)
	}
	spec.Name = strings.TrimSpace(spec.Name)
	if spec.Name == "" {
		return spec, fmt.Errorf("rule %s: name is required", spec.ID)
	}
	if len(spec.Name) > 128 {
		return spec, fmt.Errorf("rule %s: name exceeds 128 bytes", spec.ID)
	}
	if len(spec.Description) > 512 {
		return spec, fmt.Errorf("rule %s: description exceeds 512 bytes", spec.ID)
	}
	if spec.Severity == "" {
		spec.Severity = string(DefaultSeverity)
	}
	if !ValidSeverity(spec.Severity) {
		return spec, fmt.Errorf("rule %s: invalid severity %q (want info|low|medium|high|critical)", spec.ID, spec.Severity)
	}
	p := len(spec.Pattern)
	if p == 0 {
		return spec, fmt.Errorf("rule %s: pattern is required", spec.ID)
	}
	if p > limits.MaxPatternBytes {
		return spec, fmt.Errorf("rule %s: pattern is %d bytes, limit is %d", spec.ID, p, limits.MaxPatternBytes)
	}
	re, err := regexp.Compile(spec.Pattern)
	if err != nil {
		return spec, fmt.Errorf("rule %s: pattern: %v", spec.ID, err)
	}
	if re.MatchString("") {
		return spec, fmt.Errorf("rule %s: pattern can match the empty string", spec.ID)
	}
	if g := spec.ValueGroup; g != -1 && (g < 0 || g > re.NumSubexp()) {
		return spec, fmt.Errorf("rule %s: value_group %d out of range (pattern has %d groups)", spec.ID, g, re.NumSubexp())
	}
	kws := make([]string, 0, len(spec.Keywords))
	for _, kw := range spec.Keywords {
		kw = strings.ToLower(strings.TrimSpace(kw))
		if kw == "" {
			continue
		}
		if len(kw) > maxKeywordBytes {
			return spec, fmt.Errorf("rule %s: keyword %q exceeds %d bytes", spec.ID, kw, maxKeywordBytes)
		}
		kws = append(kws, kw)
		if len(kws) > maxKeywordsPerRule {
			return spec, fmt.Errorf("rule %s: more than %d keywords", spec.ID, maxKeywordsPerRule)
		}
	}
	spec.Keywords = kws
	return spec, nil
}

// builtinRuleSpecs projects the shared extract catalog into the engine's
// rule shape. The builtin ValueGroup is -1 (last non-empty capture group)
// to preserve the extract mining convention byte-for-byte.
func builtinRuleSpecs() []RuleSpec {
	src := extract.BuiltInSecretRules()
	out := make([]RuleSpec, 0, len(src))
	for _, s := range src {
		out = append(out, RuleSpec{
			ID:          s.ID,
			Name:        s.Name,
			Pattern:     s.Pattern,
			Keywords:    s.Keywords,
			Severity:    s.Severity,
			Description: s.Description,
			ValueGroup:  -1,
		})
	}
	return out
}
