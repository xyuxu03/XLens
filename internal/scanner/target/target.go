// Package target parses, classifies, normalizes and deduplicates scan targets.
//
// Supported types: domain, subdomain, ip, ip_range, cidr, asn, url. Parsing is
// pure logic (no IO, no network); expansion of expansive types (asn/cidr/
// ip_range) lives in the planner.
package target

import (
	"bufio"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

var asnRe = regexp.MustCompile(`(?i)^as[0-9]+$`)

// Skipped records an input that could not be parsed, with the reason.
type Skipped struct {
	Raw    string `json:"raw"`
	Reason string `json:"reason"`
}

// Classify determines the TargetType of a raw value.
func Classify(raw string) (model.TargetType, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("empty target")
	}
	if asnRe.MatchString(s) {
		return model.TargetASN, nil
	}
	if strings.Contains(s, "://") {
		return model.TargetURL, nil
	}
	if strings.Contains(s, "-") {
		if _, _, err := ParseRange(s); err == nil {
			return model.TargetIPRange, nil
		}
	}
	if strings.Contains(s, "/") {
		if _, err := asset.NormalizeCIDR(s); err == nil {
			return model.TargetCIDR, nil
		}
	}
	if _, err := asset.NormalizeIP(s); err == nil {
		return model.TargetIP, nil
	}
	if fqdn, err := asset.NormalizeFQDN(s); err == nil {
		return classifyDomain(fqdn), nil
	}
	return "", fmt.Errorf("unrecognized target %q", raw)
}

// classifyDomain splits hostnames into registrable domains vs subdomains using
// the public suffix list.
func classifyDomain(fqdn string) model.TargetType {
	etld1, err := publicsuffix.EffectiveTLDPlusOne(fqdn)
	if err != nil {
		return model.TargetDomain
	}
	if strings.EqualFold(etld1, fqdn) {
		return model.TargetDomain
	}
	return model.TargetSubdomain
}

// Normalize returns the canonical form of a target value for its type.
func Normalize(t model.TargetType, raw string) (string, error) {
	switch t {
	case model.TargetDomain, model.TargetSubdomain:
		return asset.NormalizeFQDN(raw)
	case model.TargetIP:
		ip, err := asset.NormalizeIP(raw)
		if err != nil {
			return "", err
		}
		return ip.String(), nil
	case model.TargetCIDR:
		p, err := asset.NormalizeCIDR(raw)
		if err != nil {
			return "", err
		}
		return p.String(), nil
	case model.TargetURL:
		return asset.NormalizeURL(raw)
	case model.TargetASN:
		return asset.NormalizeASN(raw)
	case model.TargetIPRange:
		return NormalizeRange(raw)
	}
	return "", fmt.Errorf("unknown target type %q", t)
}

// ParseRange parses "start-end" into two normalized addresses of the same
// family with start <= end.
func ParseRange(raw string) (netip.Addr, netip.Addr, error) {
	parts := strings.SplitN(strings.TrimSpace(raw), "-", 2)
	if len(parts) != 2 {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("ip_range %q: want start-end", raw)
	}
	start, err := netip.ParseAddr(strings.TrimSpace(parts[0]))
	if err != nil {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("ip_range %q: bad start: %w", raw, err)
	}
	end, err := netip.ParseAddr(strings.TrimSpace(parts[1]))
	if err != nil {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("ip_range %q: bad end: %w", raw, err)
	}
	start = start.Unmap()
	end = end.Unmap()
	if start.Is4() != end.Is4() {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("ip_range %q: mixed address family", raw)
	}
	if end.Less(start) {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("ip_range %q: end before start", raw)
	}
	return start, end, nil
}

// NormalizeRange returns the canonical "start-end" form of an ip_range.
func NormalizeRange(raw string) (string, error) {
	start, end, err := ParseRange(raw)
	if err != nil {
		return "", err
	}
	return start.String() + "-" + end.String(), nil
}

// parser accumulates classified, normalized, deduplicated targets.
type parser struct {
	seen    map[string]struct{}
	targets []*model.Target
	skipped []Skipped
	seq     int
}

func (p *parser) add(raw string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return
	}
	t, err := Classify(s)
	if err != nil {
		p.skipped = append(p.skipped, Skipped{Raw: raw, Reason: err.Error()})
		return
	}
	v, err := Normalize(t, s)
	if err != nil {
		p.skipped = append(p.skipped, Skipped{Raw: raw, Reason: err.Error()})
		return
	}
	key := string(t) + "\x00" + v
	if _, ok := p.seen[key]; ok {
		return
	}
	p.seen[key] = struct{}{}
	p.targets = append(p.targets, &model.Target{
		Seq:   p.seq,
		Type:  t,
		Value: v,
		State: model.TargetStatePending,
	})
	p.seq++
}

// Parse classifies, normalizes and dedupes raw inputs into Targets with stable
// Seq. Invalid inputs are collected into skipped (never fatal).
func Parse(inputs []string) (targets []*model.Target, skipped []Skipped) {
	p := &parser{seen: make(map[string]struct{}, len(inputs))}
	for _, raw := range inputs {
		p.add(raw)
	}
	return p.targets, p.skipped
}

// ParseFile streams line-delimited targets from r without loading the whole
// file into memory.
func ParseFile(r io.Reader) (targets []*model.Target, skipped []Skipped, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	p := &parser{seen: make(map[string]struct{})}
	for sc.Scan() {
		p.add(sc.Text())
	}
	if err := sc.Err(); err != nil {
		return nil, nil, fmt.Errorf("read targets: %w", err)
	}
	return p.targets, p.skipped, nil
}
