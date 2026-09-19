package pipeline

import (
	"net/url"
	"sort"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
)

func PassiveRules() []Rule {
	return []Rule{
		{
			Name:       "domain->subfinder",
			OnType:     asset.TypeDomain,
			Capability: "subfinder",
			Params: func(a *asset.Asset) map[string]any {
				return map[string]any{"domain": a.Value}
			},
		},
		{
			Name:       "subdomain->dnsx",
			OnType:     asset.TypeSubdomain,
			Capability: "dnsx",
			Match: func(a *asset.Asset) bool {
				return a.Source == "subfinder"
			},
			Params: func(a *asset.Asset) map[string]any {
				return map[string]any{"names": []string{a.Value}, "cdn_check": true}
			},
		},
		{
			Name:       "subdomain->httpx",
			OnType:     asset.TypeSubdomain,
			Capability: "httpx",
			Params: func(a *asset.Asset) map[string]any {
				return map[string]any{"targets": []string{a.Value}, "tech_detect": true}
			},
		},
		{
			Name:       "url->tlsx",
			OnType:     asset.TypeURL,
			Capability: "tlsx",
			Match: func(a *asset.Asset) bool {
				return strings.HasPrefix(a.Value, "https://")
			},
			Key: func(a *asset.Asset) string {
				return urlHostPort(a.Value)
			},
			Params: func(a *asset.Asset) map[string]any {
				return map[string]any{"hosts": []string{urlHostPort(a.Value)}}
			},
		},
		{
			Name:       "ip->asn",
			OnType:     asset.TypeIP,
			Capability: "asn",
			Params: func(a *asset.Asset) map[string]any {
				return map[string]any{"ips": []string{a.Value}}
			},
		},
		{
			Name:       "cert->dnsx-san",
			OnType:     asset.TypeCertificate,
			Capability: "dnsx",
			Match: func(a *asset.Asset) bool {
				return a.Source == "tlsx"
			},
			Key: func(a *asset.Asset) string {
				return strings.Join(sanCandidates(a), ",")
			},
			Params: func(a *asset.Asset) map[string]any {
				names := sanCandidates(a)
				if len(names) == 0 {
					return nil
				}
				return map[string]any{"names": names}
			},
		},
	}
}

func sanCandidates(a *asset.Asset) []string {
	var raw []string
	if sans, ok := a.Attrs["sans"].([]string); ok {
		raw = append(raw, sans...)
	}
	if cn, ok := a.Attrs["cn"].(string); ok && cn != "" {
		raw = append(raw, cn)
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		r = strings.TrimSpace(r)
		if r == "" || strings.HasPrefix(r, "*.") {
			continue
		}
		if _, err := asset.Normalize(asset.TypeSubdomain, r); err != nil {
			continue
		}
		if _, dup := seen[r]; dup {
			continue
		}
		seen[r] = struct{}{}
		out = append(out, strings.ToLower(r))
	}
	sort.Strings(out)
	return out
}

func urlHostPort(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + port
}
