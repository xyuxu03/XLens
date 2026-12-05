package sensitive

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/cloudflare/ahocorasick"
	"github.com/xyuxu/xlens/internal/extract"
)

// Limits bound every dimension the engine consumes. Each field carries a
// default (DefaultLimits), a floor and a hard ceiling. Values outside the
// allowed range are a configuration error at NewEngine time — a limit that
// silently clamped itself would defeat the point of having it.
//
// Window geometry, i.e. what these numbers GUARANTEE: a token is found
// whole-in-one-window whenever its length is ≤ ChunkOverlap (the last
// ChunkOverlap bytes of window N are the first bytes of window N+1; anything
// straddling a boundary fits the next window). The engine deliberately does
// NOT support unbounded tokens: the detection ceiling is ChunkOverlap
// (validate enforces ChunkOverlap ≥ MaxMatchBytes, so every token whose
// value the engine would even keep is always detectable), and the value kept
// per finding is additionally truncated to MaxMatchBytes. Tokens longer
// than ChunkOverlap can straddle a window boundary undetected — that is the
// documented upper bound, not a bug.
type Limits struct {
	// MaxBodyBytes rejects inputs larger than this before any scanning.
	MaxBodyBytes int
	// ChunkBytes and ChunkOverlap set the scanning window geometry. A token
	// crossing a window boundary is caught as long as it is at most
	// ChunkOverlap bytes long.
	ChunkBytes   int
	ChunkOverlap int
	// MaxRules bounds the total compiled rule count (builtin + custom).
	MaxRules int
	// MaxPatternBytes bounds one rule's regex length.
	MaxPatternBytes int
	// MaxFindings aborts scanning (with a truncation note) once reached.
	MaxFindings int
	// MaxMatchBytes truncates the raw value kept per finding. Must be ≤
	// ChunkOverlap: a longer value could never have been guaranteed to be
	// matched whole on a boundary-crossing window in the first place.
	MaxMatchBytes int
	// MaxContextBytes truncates the context snippet per finding.
	MaxContextBytes int
	// MaxPDFFileBytes bounds a PDF body accepted for extraction.
	MaxPDFFileBytes int
	// MaxPDFTextBytes bounds the text extracted from a PDF (extraction
	// stops at the cap and records a truncation note).
	MaxPDFTextBytes int
}

// DefaultLimits returns the production limits: an 8 MiB body cap (matching
// the JS fetch cap), 256 KiB windows with a 4096-byte overlap — eight times
// the max kept value (512), so JWT-sized (~1-2 KB) and other chunky tokens
// that cross a window boundary are caught instead of lost, a 180-byte
// context (matching the extract secret context), a 2 MiB PDF text budget.
func DefaultLimits() Limits {
	return Limits{
		MaxBodyBytes:    8 << 20,
		ChunkBytes:      1 << 18,
		ChunkOverlap:    4096,
		MaxRules:        512,
		MaxPatternBytes: 2048,
		MaxFindings:     10000,
		MaxMatchBytes:   512,
		MaxContextBytes: 180,
		MaxPDFFileBytes: 8 << 20,
		MaxPDFTextBytes: 2 << 20,
	}
}

// validateLimits enforces the floors and hard ceilings. The numbers here are
// policy, not theory: they keep one scan inside a few MB of memory and a few
// thousand regex passes, on any body, from any source.
func validateLimits(l Limits) error {
	ranges := []struct {
		name    string
		value   int
		atLeast int
		atMost  int
	}{
		{"max_body_bytes", l.MaxBodyBytes, 1 << 10, 64 << 20},
		{"chunk_bytes", l.ChunkBytes, 1 << 12, 16 << 20},
		{"chunk_overlap", l.ChunkOverlap, 16, 32 << 10},
		{"max_rules", l.MaxRules, 10, 4096},
		{"max_pattern_bytes", l.MaxPatternBytes, 32, 16384},
		{"max_findings", l.MaxFindings, 1, 100000},
		{"max_match_bytes", l.MaxMatchBytes, 64, 8192},
		{"max_context_bytes", l.MaxContextBytes, 64, 1024},
		{"max_pdf_file_bytes", l.MaxPDFFileBytes, 1 << 10, 64 << 20},
		{"max_pdf_text_bytes", l.MaxPDFTextBytes, 1 << 10, 16 << 20},
	}
	for _, r := range ranges {
		if r.value < r.atLeast || r.value > r.atMost {
			return fmt.Errorf("limits.%s = %d out of range [%d,%d]",
				r.name, r.value, r.atLeast, r.atMost)
		}
	}
	// The guarantee behind the geometry: every token whose value the engine
	// would keep (≤ MaxMatchBytes) must fit one overlap window when it
	// crosses a chunk boundary. A chunk_overlap shorter than max_match_bytes
	// can silently LOSE exactly the longest, most valuable tokens.
	if l.ChunkOverlap < l.MaxMatchBytes {
		return fmt.Errorf("limits.chunk_overlap (%d) must be >= limits.max_match_bytes (%d): a boundary-crossing token is only guaranteed when it fits one overlap window",
			l.ChunkOverlap, l.MaxMatchBytes)
	}
	if l.ChunkOverlap >= l.ChunkBytes {
		return fmt.Errorf("limits.chunk_overlap (%d) must be < limits.chunk_bytes (%d)", l.ChunkOverlap, l.ChunkBytes)
	}
	if l.ChunkOverlap*2 >= l.ChunkBytes {
		return fmt.Errorf("limits.chunk_overlap (%d) must be smaller than half of chunk_bytes (%d)", l.ChunkOverlap, l.ChunkBytes)
	}
	return nil
}

// Config builds an Engine.
type Config struct {
	// CustomRules are user-defined rules managed by the console (or loaded
	// from YAML). They are validated by the same strict rules as built-ins.
	CustomRules []RuleSpec
	// DisableRules removes rule IDs (built-in or custom) from the snapshot.
	// Disabling an unknown ID is a configuration error.
	DisableRules []string
	// DisablePrefilter runs every rule on every window — no Aho-Corasick
	// gate. It exists as the A/B control for the recall-parity tests and as
	// an operational escape hatch; production keeps it false.
	DisablePrefilter bool
	// Limits zero fields fall back to DefaultLimits.
	Limits Limits
}

// Engine is the immutable detection snapshot: compiled rules (built-in from
// the shared extract catalog plus custom rules), the keyword automaton and
// the validated limits. It holds no mutable state and is safe for concurrent
// Scan calls from any number of goroutines.
type Engine struct {
	rules     []compiledRule
	limits    Limits
	prefilter bool
	// kwMatcher matches the sorted dict keywords; dict maps automaton
	// indexes back to the keyword strings. Both are nil when the prefilter
	// is off or no rule declares keywords.
	kwMatcher *ahocorasick.Matcher
	dict      []string
	// kwIndex maps a lowercased keyword to the rule indexes claiming it.
	kwIndex map[string][]int
	// fullScan holds indexes of rules with no keywords: they always run.
	fullScan []int
	// disabled records the effective disabled set (kept for future
	// management reporting; the compiled snapshot only has survivors).
	disabled map[string]bool
}

// NewEngine compiles and validates the whole snapshot. Any invalid rule,
// limit or disable-reference fails the build with an explicit error — a
// half-compiled engine is never returned.
func NewEngine(cfg Config) (*Engine, error) {
	limits := cfg.Limits
	if limits == (Limits{}) {
		limits = DefaultLimits()
	}
	if err := validateLimits(limits); err != nil {
		return nil, fmt.Errorf("sensitive engine: %w", err)
	}

	e := &Engine{limits: limits, prefilter: !cfg.DisablePrefilter, disabled: map[string]bool{}, kwIndex: map[string][]int{}}

	builtinIDs := map[string]bool{}
	for _, s := range extract.BuiltInSecretRules() {
		builtinIDs[s.ID] = true
	}

	// Order matters and is stable: the built-in catalog first (catalog
	// order), then custom rules in config order.
	type sourceSpecs struct {
		specs []RuleSpec
		label string
	}
	seen := map[string]string{} // rule id -> defining source (added or disabled-by-flag)
	for _, src := range []sourceSpecs{
		{builtinRuleSpecs(), ProviderBuiltin},
		{cfg.CustomRules, ProviderCustom},
	} {
		for _, draft := range src.specs {
			draft.ID = strings.TrimSpace(draft.ID)
			spec, err := validateRuleSpec(draft, limits)
			if err != nil {
				return nil, fmt.Errorf("sensitive engine: %w", err)
			}
			if src.label == ProviderCustom && builtinIDs[spec.ID] {
				return nil, fmt.Errorf("sensitive engine: custom rule id %q collides with a built-in rule", spec.ID)
			}
			if prev, dup := seen[spec.ID]; dup {
				return nil, fmt.Errorf("sensitive engine: duplicate rule id %q (already defined by %s)", spec.ID, prev)
			}
			seen[spec.ID] = src.label
			re, err := regexp.Compile(spec.Pattern)
			if err != nil {
				return nil, fmt.Errorf("sensitive engine: rule %s: %w", spec.ID, err)
			}
			cr := compiledRule{RuleSpec: spec, re: re, source: src.label}
			if !spec.enabledOrDefault() {
				// Custom rules may ship disabled: keep them out of the
				// compiled snapshot, remember them for Rules().
				e.disabled[spec.ID] = true
				continue
			}
			e.addRule(cr)
		}
	}
	if len(e.rules) > limits.MaxRules {
		return nil, fmt.Errorf("sensitive engine: %d rules exceeds limit %d", len(e.rules), limits.MaxRules)
	}

	// Disable-list: strict — every id must exist (configuring against a
	// renamed rule should fail loudly at build, not silently keep scanning).
	for _, id := range cfg.DisableRules {
		id = strings.TrimSpace(id)
		if e.findRule(id) == nil {
			return nil, fmt.Errorf("sensitive engine: disable_rules references unknown rule %q", id)
		}
		e.disabled[id] = true
	}
	if len(e.disabled) > 0 {
		kept := make([]compiledRule, 0, len(e.rules))
		for _, r := range e.rules {
			if !e.disabled[r.ID] {
				kept = append(kept, r)
			}
		}
		e.rules = kept
		e.reindex()
	}

	// Keyword automaton over the (deduplicated) keyword dictionary.
	if e.prefilter && len(e.kwIndex) > 0 {
		kws := make([]string, 0, len(e.kwIndex))
		for kw := range e.kwIndex {
			kws = append(kws, kw)
		}
		sort.Strings(kws) // deterministic automaton across restarts
		e.dict = kws
		e.kwMatcher = ahocorasick.NewStringMatcher(kws)
	}
	return e, nil
}

// addRule appends one compiled rule and registers its keywords.
func (e *Engine) addRule(cr compiledRule) {
	idx := len(e.rules)
	e.rules = append(e.rules, cr)
	for _, kw := range cr.Keywords {
		e.kwIndex[kw] = append(e.kwIndex[kw], idx)
	}
	if len(cr.Keywords) == 0 {
		e.fullScan = append(e.fullScan, idx)
	}
}

// reindex rebuilds kwIndex/fullScan after the ruleset changed (removals
// shift the indexes).
func (e *Engine) reindex() {
	e.kwIndex = map[string][]int{}
	e.fullScan = e.fullScan[:0]
	for i := range e.rules {
		for _, kw := range e.rules[i].Keywords {
			e.kwIndex[kw] = append(e.kwIndex[kw], i)
		}
		if len(e.rules[i].Keywords) == 0 {
			e.fullScan = append(e.fullScan, i)
		}
	}
}

// findRule returns the compiled rule with the id, or nil.
func (e *Engine) findRule(id string) *compiledRule {
	for i := range e.rules {
		if e.rules[i].ID == id {
			return &e.rules[i]
		}
	}
	return nil
}

// EffectiveLimits returns the limits the engine was built with (for
// operators inspecting a live snapshot).
func (e *Engine) EffectiveLimits() Limits { return e.limits }

// Rules returns the effective (enabled) rule set in stable order: built-ins
// first (catalog order), then custom rules. Disabled rules are not listed.
func (e *Engine) Rules() []RuleInfo {
	out := make([]RuleInfo, 0, len(e.rules))
	for _, r := range e.rules {
		out = append(out, RuleInfo{
			ID: r.ID, Name: r.Name, Severity: r.Severity, Description: r.Description,
			Keywords: append([]string(nil), r.Keywords...), ValueGroup: r.ValueGroup, Source: r.source,
		})
	}
	return out
}
