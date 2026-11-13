package fingerprint

import (
	"regexp"
	"sort"
	"strings"

	"github.com/cloudflare/ahocorasick"
)

// Matcher is an efficient snapshot matcher over the operator-managed rule
// library. Rules are seeded from the embedded corpora on first boot and then
// fully editable, so the console and the scanner share one source of truth.
//
// Non-regex patterns are matched with one Aho-Corasick pass per response field
// (body/title/server/headers/url/cert). Regex rules are prefiltered through a
// second Aho-Corasick index built from their longest literal run, so a 2MB
// response only evaluates the handful of plausible expressions.
type Matcher struct {
	words   map[string]*fieldWords
	regexes map[string]*fieldRegex
	favicon map[string][]string
}

type fieldWords struct {
	ac     *ahocorasick.Matcher
	names  [][]string
	strong []bool
}

type regexRule struct {
	name string
	re   *regexp.Regexp
	hint string
}

type fieldRegex struct {
	rules    []regexRule
	hintAC   *ahocorasick.Matcher
	hintRefs [][]int
	noHint   []int
}

// NewMatcher compiles a rule snapshot. Rules with unknown fields or invalid
// regexes are skipped (the library validates on write, so this only guards
// legacy rows).
func NewMatcher(rules []Rule) *Matcher {
	m := &Matcher{
		words:   map[string]*fieldWords{},
		regexes: map[string]*fieldRegex{},
		favicon: map[string][]string{},
	}
	collected := map[string]map[string][]string{} // field -> pattern -> names
	regexByField := map[string][]regexRule{}
	for _, rule := range rules {
		field := normalizeRuleField(rule.Field)
		pattern := strings.TrimSpace(rule.Pattern)
		if rule.Name == "" || pattern == "" {
			continue
		}
		if field == FieldFavicon {
			m.favicon[pattern] = append(m.favicon[pattern], rule.Name)
			continue
		}
		if rule.Regex {
			re, err := regexp.Compile(pattern)
			if err != nil {
				continue
			}
			regexByField[field] = append(regexByField[field], regexRule{name: rule.Name, re: re, hint: literalHint(pattern)})
			continue
		}
		if collected[field] == nil {
			collected[field] = map[string][]string{}
		}
		key := strings.ToLower(pattern)
		collected[field][key] = append(collected[field][key], rule.Name)
	}
	for field, patterns := range collected {
		dict := make([]string, 0, len(patterns))
		for p := range patterns {
			dict = append(dict, p)
		}
		sort.Strings(dict)
		fw := &fieldWords{
			ac:     ahocorasick.NewStringMatcher(dict),
			names:  make([][]string, len(dict)),
			strong: make([]bool, len(dict)),
		}
		for i, p := range dict {
			fw.names[i] = dedupe(patterns[p])
			fw.strong[i] = strongPattern(p)
		}
		m.words[field] = fw
	}
	for field, list := range regexByField {
		m.regexes[field] = buildFieldRegex(list)
	}
	return m
}

func buildFieldRegex(rules []regexRule) *fieldRegex {
	fr := &fieldRegex{rules: rules}
	byHint := map[string][]int{}
	for i, rule := range rules {
		if rule.hint == "" {
			fr.noHint = append(fr.noHint, i)
			continue
		}
		byHint[rule.hint] = append(byHint[rule.hint], i)
	}
	hints := make([]string, 0, len(byHint))
	for hint := range byHint {
		hints = append(hints, hint)
	}
	sort.Strings(hints)
	fr.hintAC = ahocorasick.NewStringMatcher(hints)
	fr.hintRefs = make([][]int, len(hints))
	for i, hint := range hints {
		fr.hintRefs[i] = byHint[hint]
	}
	return fr
}

// Match returns the names of rules that hit the probe attributes, applying the
// same confidence gate as the embedded matcher (one strong pattern or two
// independent weak patterns).
func (m *Matcher) Match(attrs map[string]any) []string {
	if m == nil || len(attrs) == 0 {
		return nil
	}
	type evidence struct {
		strong bool
		weak   int
	}
	hits := map[string]*evidence{}
	mark := func(name string, strong bool) {
		if name == "" {
			return
		}
		e := hits[name]
		if e == nil {
			e = &evidence{}
			hits[name] = e
		}
		if strong {
			e.strong = true
		} else {
			e.weak++
		}
	}

	for field, fw := range m.words {
		text := ruleFieldText(attrs, field)
		if text == "" {
			continue
		}
		lower := strings.ToLower(text)
		for _, idx := range fw.ac.Match([]byte(lower)) {
			if idx < 0 || idx >= len(fw.names) {
				continue
			}
			for _, name := range fw.names[idx] {
				mark(name, fw.strong[idx])
			}
		}
	}

	for field, fr := range m.regexes {
		text := ruleFieldText(attrs, field)
		if text == "" {
			continue
		}
		lower := strings.ToLower(text)
		seen := make([]bool, len(fr.rules))
		run := func(idx int) {
			if idx < 0 || idx >= len(fr.rules) || seen[idx] {
				return
			}
			seen[idx] = true
			rule := fr.rules[idx]
			if rule.re.MatchString(text) {
				mark(rule.name, true)
			}
		}
		if fr.hintAC != nil {
			for _, idx := range fr.hintAC.Match([]byte(lower)) {
				if idx < 0 || idx >= len(fr.hintRefs) {
					continue
				}
				for _, ruleIdx := range fr.hintRefs[idx] {
					run(ruleIdx)
				}
			}
		}
		for _, ruleIdx := range fr.noHint {
			run(ruleIdx)
		}
	}

	if hash := attrText(attrs, "favicon_hash"); hash != "" {
		for _, name := range m.favicon[hash] {
			mark(name, true)
		}
	}

	out := make([]string, 0, len(hits))
	for name, e := range hits {
		if e.strong || e.weak >= 2 {
			out = append(out, name)
		}
	}
	return dedupe(out)
}

func normalizeRuleField(field string) string {
	switch strings.ToLower(strings.TrimSpace(field)) {
	case FieldTitle:
		return FieldTitle
	case FieldServer:
		return FieldServer
	case FieldHeaders:
		return FieldHeaders
	case FieldURL:
		return FieldURL
	case FieldCert:
		return FieldCert
	case FieldFavicon:
		return FieldFavicon
	default:
		return FieldBody
	}
}

func ruleFieldText(attrs map[string]any, field string) string {
	switch field {
	case FieldHeaders:
		if text := attrText(attrs, "raw_headers"); text != "" {
			return text
		}
		return attrText(attrs, "headers")
	case FieldServer:
		if text := attrText(attrs, "server"); text != "" {
			return text
		}
		return attrText(attrs, "webserver")
	default:
		return attrText(attrs, field)
	}
}
