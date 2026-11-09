// Package cdn implements user-managed CDN identification rules. Rules are
// compiled into an immutable matcher so request-time detection never needs to
// access the rule store.
package cdn

import (
	"fmt"
	"net/netip"
	"strings"
	"time"
	"unicode"
)

// Rule identifies a CDN provider by one or more IP prefixes and/or CNAME
// suffixes. A rule matches when any enabled criterion matches.
type Rule struct {
	ID            string    `json:"id"`
	Provider      string    `json:"provider"`
	CIDRs         []string  `json:"cidrs"`
	CNAMESuffixes []string  `json:"cname_suffixes"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// Validate normalizes and strictly validates a rule before persistence.
// Prefixes are canonicalized with netip; suffixes are lowercase DNS names
// without a leading or trailing dot.
func (r *Rule) Validate() error {
	r.Provider = strings.TrimSpace(r.Provider)
	if r.Provider == "" {
		return fmt.Errorf("provider is required")
	}

	cidrs := make([]string, 0, len(r.CIDRs))
	seenCIDRs := make(map[string]struct{}, len(r.CIDRs))
	for _, raw := range r.CIDRs {
		value := strings.TrimSpace(raw)
		if value == "" {
			return fmt.Errorf("cidr must not be empty")
		}
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return fmt.Errorf("invalid cidr %q: %w", raw, err)
		}
		value = prefix.Masked().String()
		if _, dup := seenCIDRs[value]; dup {
			continue
		}
		seenCIDRs[value] = struct{}{}
		cidrs = append(cidrs, value)
	}
	r.CIDRs = cidrs

	suffixes := make([]string, 0, len(r.CNAMESuffixes))
	seenSuffixes := make(map[string]struct{}, len(r.CNAMESuffixes))
	for _, raw := range r.CNAMESuffixes {
		value, err := NormalizeCNAMESuffix(raw)
		if err != nil {
			return err
		}
		if _, dup := seenSuffixes[value]; dup {
			continue
		}
		seenSuffixes[value] = struct{}{}
		suffixes = append(suffixes, value)
	}
	r.CNAMESuffixes = suffixes

	if len(r.CIDRs) == 0 && len(r.CNAMESuffixes) == 0 {
		return fmt.Errorf("at least one cidr or cname suffix is required")
	}
	return nil
}

// NormalizeCNAMESuffix converts a CNAME suffix to its canonical matching form.
func NormalizeCNAMESuffix(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	// Both "cdn.example.net" and the common suffix notation
	// ".cdn.example.net" are accepted. A single final dot is the DNS root.
	value = strings.TrimPrefix(value, ".")
	value = strings.TrimSuffix(value, ".")
	if value == "" {
		return "", fmt.Errorf("cname suffix must not be empty")
	}
	if len(value) > 253 {
		return "", fmt.Errorf("invalid cname suffix %q: name is too long", raw)
	}
	for _, r := range value {
		if unicode.IsSpace(r) || strings.ContainsRune("/\\:@[]*", r) {
			return "", fmt.Errorf("invalid cname suffix %q", raw)
		}
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || len(label) > 63 {
			return "", fmt.Errorf("invalid cname suffix %q", raw)
		}
	}
	return value, nil
}

// MatchFunc is the dependency-free hook shared by services, reducers and
// adapters. ips may contain A and/or AAAA values; cnames may contain a complete
// CNAME chain.
type MatchFunc func(ips, cnames []string) (provider string, ok bool)

// Matcher is an immutable, compiled rule snapshot and is safe for concurrent
// use.
type Matcher struct {
	rules []compiledRule
}

type compiledRule struct {
	provider string
	prefixes []netip.Prefix
	suffixes []string
}

// NewMatcher compiles enabled, valid rules. Invalid persisted rows are skipped
// defensively; normal writes are validated before they reach the store.
func NewMatcher(rules []Rule) *Matcher {
	m := &Matcher{rules: make([]compiledRule, 0, len(rules))}
	for i := range rules {
		rule := rules[i]
		if !rule.Enabled {
			continue
		}
		if err := rule.Validate(); err != nil {
			continue
		}
		compiled := compiledRule{
			provider: rule.Provider,
			prefixes: make([]netip.Prefix, 0, len(rule.CIDRs)),
			suffixes: append([]string(nil), rule.CNAMESuffixes...),
		}
		for _, value := range rule.CIDRs {
			// Validate above guarantees ParsePrefix succeeds.
			prefix, err := netip.ParsePrefix(value)
			if err == nil {
				compiled.prefixes = append(compiled.prefixes, prefix.Masked())
			}
		}
		m.rules = append(m.rules, compiled)
	}
	return m
}

// Match returns the provider of the first matching enabled rule. DNS suffix
// matching is label-aware: "notcdn.example.net" does not match
// "cdn.example.net".
func (m *Matcher) Match(ips, cnames []string) (string, bool) {
	if m == nil {
		return "", false
	}
	addrs := make([]netip.Addr, 0, len(ips))
	for _, raw := range ips {
		value := strings.TrimSpace(raw)
		if len(value) >= 2 && value[0] == '[' && value[len(value)-1] == ']' {
			value = value[1 : len(value)-1]
		}
		addr, err := netip.ParseAddr(value)
		if err != nil {
			continue
		}
		addrs = append(addrs, addr.WithZone(""))
	}
	names := make([]string, 0, len(cnames))
	for _, raw := range cnames {
		name := strings.ToLower(strings.TrimSpace(raw))
		name = strings.TrimSuffix(name, ".")
		if name != "" {
			names = append(names, name)
		}
	}

	for _, rule := range m.rules {
		for _, addr := range addrs {
			for _, prefix := range rule.prefixes {
				if prefix.Contains(addr) {
					return rule.provider, true
				}
			}
		}
		for _, name := range names {
			for _, suffix := range rule.suffixes {
				if name == suffix || strings.HasSuffix(name, "."+suffix) {
					return rule.provider, true
				}
			}
		}
	}
	return "", false
}
