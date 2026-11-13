// Package reduce holds the per-capability Reducer registry: the third typed
// seam (Contract / Converter / Reducer) that turns a capability result into
// asset findings. Reducers are pure, PD-free and unit-testable (ADR 0006).
package reduce

import (
	"fmt"
	"net/url"
	"strings"
	"sync"

	"golang.org/x/net/publicsuffix"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/cdn"
)

// techMatcher is the optional custom-fingerprint hook (set by main once the
// rule library is loaded). Nil disables user rules.
var techMatcher func(attrs map[string]any) []string

// SetTechnologyMatcher wires the custom fingerprint library into the reducer.
func SetTechnologyMatcher(fn func(map[string]any) []string) { techMatcher = fn }

var customCDNMatcher struct {
	sync.RWMutex
	fn cdn.MatchFunc
}

// SetCDNMatcher wires the custom CDN snapshot into both DNS and HTTP reducers.
// It is a fallback/standalone wiring point: adapters may use their own
// SetMatcher hook, and running both is harmless because detections are merged.
func SetCDNMatcher(matcher cdn.MatchFunc) {
	customCDNMatcher.Lock()
	customCDNMatcher.fn = matcher
	customCDNMatcher.Unlock()
}

func matchCustomCDN(ips, cnames []string) (string, bool) {
	customCDNMatcher.RLock()
	matcher := customCDNMatcher.fn
	customCDNMatcher.RUnlock()
	if matcher == nil {
		return "", false
	}
	return matcher(ips, cnames)
}

// Reducer maps a capability result value to zero or more asset findings.
type Reducer func(result any) []asset.Finding

var registry = map[string]Reducer{}

// Register adds a reducer for a capability name.
func Register(capabilityName string, r Reducer) { registry[capabilityName] = r }

// For returns the reducer for a capability, or false.
func For(capabilityName string) (Reducer, bool) {
	r, ok := registry[capabilityName]
	return r, ok
}

func init() {
	Register("subdomain", func(a any) []asset.Finding { return Subdomain(a.(capability.Subdomain)) })
	Register("resolve", func(a any) []asset.Finding { return Resolve(a.(capability.ResolveResult)) })
	Register("port_scan", func(a any) []asset.Finding { return Port(a.(capability.PortResult)) })
	Register("http_probe", func(a any) []asset.Finding { return HTTP(a.(capability.ProbeResult)) })
	Register("tls_inspect", func(a any) []asset.Finding { return TLS(a.(capability.TLSResult)) })
	Register("service_fingerprint", func(a any) []asset.Finding { return Fingerprint(a.(capability.FingerprintResult)) })
}

// Subdomain reduces a subdomain enumeration result.
func Subdomain(r capability.Subdomain) []asset.Finding {
	host := strings.ToLower(strings.TrimSpace(r.Host))
	if host == "" {
		return nil
	}
	f := asset.Finding{
		Type:   asset.TypeSubdomain,
		Value:  host,
		Attrs:  map[string]any{"source": r.Source},
		Source: firstNonEmpty(r.Source, "subdomain"),
	}
	if parent, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil && !strings.EqualFold(parent, host) {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelSubdomainOf,
			Target:   asset.Ref{Type: asset.TypeDomain, Value: parent},
		})
	}
	return []asset.Finding{f}
}

// DomainExtract (P2-1, ARL WebInfoHunter equivalent) reduces a JS-mined
// subdomain to a Subdomain finding with source "js_domain". The domain is
// also a stage output fed back to resolve via a feedback edge.
func DomainExtract(r capability.DomainResult) []asset.Finding {
	host := strings.ToLower(strings.TrimSpace(r.Host))
	if host == "" {
		return nil
	}
	f := asset.Finding{
		Type:  asset.TypeSubdomain,
		Value: host,
		Attrs: map[string]any{
			"source": "js_domain", "record_type": "domain", "content": host,
			"from": strings.TrimSpace(r.From), "site": strings.TrimSpace(r.From),
		},
		Source: "js_domain",
	}
	if parent, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil && !strings.EqualFold(parent, host) {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelSubdomainOf,
			Target:   asset.Ref{Type: asset.TypeDomain, Value: parent},
		})
	}
	return []asset.Finding{f}
}

// Resolve reduces a DNS resolution result to a subdomain + its IPs (+CDN).
// Wildcard DNS hits are dropped: a name that only resolves because its
// parent zone answers everything (checked via a random label probe) is not
// a real subdomain — standard bruteforce hygiene, else a wildcarded domain
// turns a 200-word dictionary into hundreds of fake assets. A name with NO
// answer (NXDOMAIN / empty response) is dropped for the same reason: the
// wordlist generates mostly non-existent names.
func Resolve(r capability.ResolveResult) []asset.Finding {
	name := strings.ToLower(strings.TrimSpace(r.Name))
	if name == "" || r.Wildcard {
		return nil
	}
	cname := strings.ToLower(strings.TrimSpace(r.CNAME))
	ips := make([]string, 0, len(r.IPs))
	for _, ip := range r.IPs {
		if ip = strings.TrimSpace(ip); ip != "" {
			ips = append(ips, ip)
		}
	}
	if len(ips) == 0 && cname == "" {
		return nil
	}
	if provider, ok := matchCustomCDN(r.IPs, []string{r.CNAME}); ok {
		if !r.IsCDN || strings.TrimSpace(r.CDNName) == "" {
			r.CDNName = provider
		}
		r.IsCDN = true
	}
	attrs := map[string]any{}
	if cname != "" {
		attrs["cname"] = cname
	}
	if r.IsCDN {
		attrs["cdn"] = r.CDNName
	}
	f := asset.Finding{
		Type:   asset.TypeSubdomain,
		Value:  name,
		Attrs:  attrs,
		Source: "resolve",
	}
	for _, ip := range ips {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelResolvesTo,
			Target:   asset.Ref{Type: asset.TypeIP, Value: ip},
		})
	}
	if cname != "" {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelCnamesTo,
			Target:   asset.Ref{Type: asset.TypeSubdomain, Value: cname},
		})
	}
	if r.IsCDN && r.CDNName != "" {
		cdn := strings.ToLower(r.CDNName)
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelProtectedBy,
			Target:   asset.Ref{Type: asset.TypeCDN, Value: cdn},
		})
	}
	out := []asset.Finding{f}
	for _, ip := range ips {
		out = append(out, asset.Finding{Type: asset.TypeIP, Value: ip, Source: "resolve"})
	}
	return out
}

// Port reduces an open-port result to a port asset bound to its IP.
func Port(r capability.PortResult) []asset.Finding {
	if r.IP == "" || r.Port <= 0 {
		return nil
	}
	proto := r.Proto
	if proto == "" {
		proto = "tcp"
	}
	f := asset.Finding{
		Type:   asset.TypePort,
		Value:  fmt.Sprintf("%s/%d/%s", r.IP, r.Port, proto),
		Attrs:  map[string]any{"tls": r.TLS},
		Source: "port_scan",
		Relations: []asset.FindingRelation{{
			Relation: asset.RelListensOn,
			Target:   asset.Ref{Type: asset.TypeIP, Value: r.IP},
			Reversed: true, // edge: ip listens_on port
		}},
	}
	return []asset.Finding{
		{Type: asset.TypeIP, Value: r.IP, Source: "port_scan"},
		f,
	}
}

// HTTP reduces an http probe result to url/webapp/service/technology/cdn assets.
func HTTP(r capability.ProbeResult) []asset.Finding {
	if r.URL == "" {
		return nil
	}
	ips := make([]string, 0, 1+len(r.A)+len(r.AAAA))
	if r.HostIP != "" {
		ips = append(ips, r.HostIP)
	}
	ips = append(ips, r.A...)
	ips = append(ips, r.AAAA...)
	if provider, ok := matchCustomCDN(ips, r.CNAMEs); ok {
		if !r.CDN || strings.TrimSpace(r.CDNName) == "" {
			r.CDNName = provider
		}
		r.CDN = true
	}
	// Redirect attribution: with follow_redirects on, httpx reports the FINAL
	// hop's status/title/headers but keeps URL = the original request. When
	// FinalURL differs, the original URL is a redirector — the response
	// belongs to the final URL, and the original gets only a redirect_to
	// marker plus an edge to the final URL. Without this, a 301 origin like
	// https://ksyun.com/ would be recorded as "200 <final title>", the final
	// host (www.ksyun.com) would never become its own asset, and the
	// redirect intel would be lost.
	originalURL := strings.TrimSpace(r.Input)
	if originalURL == "" {
		originalURL = r.URL
	}
	finalURL := strings.TrimSpace(r.FinalURL)
	if finalURL == "" {
		finalURL = r.URL
	}
	redirected := originalURL != "" && normalizeURLLoosely(originalURL) != normalizeURLLoosely(finalURL)
	effURL := r.URL
	if redirected {
		effURL = finalURL
	}
	attrs := map[string]any{}
	if r.StatusCode != 0 {
		attrs["status_code"] = r.StatusCode
	}
	if r.Title != "" {
		attrs["title"] = r.Title
	}
	if r.Body != "" {
		attrs["body"] = r.Body
	}
	if r.FavIconHash != "" {
		attrs["favicon_hash"] = r.FavIconHash
	}
	if r.WebServer != "" {
		attrs["webserver"] = r.WebServer
	}
	if r.ContentLength != 0 {
		attrs["content_length"] = r.ContentLength
	}
	if r.CDN {
		attrs["cdn"] = r.CDNName
	}
	if redirected {
		attrs["redirected_from"] = originalURL
	}
	// Recon intelligence: surface the curated response headers on both the URL
	// and the webapp so agents can see backend/auth signals without re-probing.
	if len(r.ResponseHeaders) > 0 {
		attrs["headers"] = r.ResponseHeaders
		if v := r.ResponseHeaders["Server"]; v != "" {
			attrs["server"] = v
		}
		if _, ok := r.ResponseHeaders["Www-Authenticate"]; ok || r.StatusCode == 401 || r.StatusCode == 403 {
			attrs["auth_required"] = true
		}
		if v := r.ResponseHeaders["Location"]; v != "" {
			attrs["redirect_to"] = v
		}
	}
	f := asset.Finding{
		Type:   asset.TypeURL,
		Value:  effURL,
		Attrs:  attrs,
		Source: "http_probe",
	}
	var out []asset.Finding

	// webapp (canonical origin) — carry the headers/auth signal on the origin
	// so the target-card / profile views surface them at the app level.
	if origin, err := asset.NormalizeOrigin(effURL); err == nil {
		wa := asset.Finding{Type: asset.TypeWebApp, Value: origin, Source: "http_probe"}
		if len(r.ResponseHeaders) > 0 {
			wa.Attrs = map[string]any{"headers": r.ResponseHeaders}
			if _, ok := r.ResponseHeaders["Www-Authenticate"]; ok || r.StatusCode == 401 || r.StatusCode == 403 {
				wa.Attrs["auth_required"] = true
			}
		}
		out = append(out, wa)
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelBelongsTo,
			Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
		})
	}
	// service (ip/port/scheme). httpx may omit Port for default 80/443,
	// Scheme when it can be inferred from the URL, and HostIP entirely when
	// the probe only records A/AAAA. Derive all three instead of silently
	// losing the service asset for an otherwise successful probe.
	hostIP := strings.TrimSpace(r.HostIP)
	if hostIP == "" && len(r.A) > 0 {
		hostIP = strings.TrimSpace(r.A[0])
	}
	port := r.Port
	scheme := r.Scheme
	if u, err := url.Parse(originalURL); err == nil {
		if port == "" {
			port = u.Port()
		}
		if scheme == "" {
			scheme = u.Scheme
		}
	}
	if scheme == "" {
		scheme = "http"
	}
	if port == "" {
		switch scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	if hostIP != "" && port != "" {
		svc := fmt.Sprintf("%s/%s/%s", hostIP, port, scheme)
		out = append(out, asset.Finding{Type: asset.TypeService, Value: svc, Source: "http_probe"})
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelServedBy,
			Target:   asset.Ref{Type: asset.TypeService, Value: svc},
		})
		// url host resolves to ip
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelResolvesTo,
			Target:   asset.Ref{Type: asset.TypeIP, Value: hostIP},
		})
	}
	// technologies
	technologies := make([]string, 0, len(r.Technologies))
	seenTech := map[string]struct{}{}
	for _, tech := range r.Technologies {
		t := strings.ToLower(strings.TrimSpace(tech))
		if t == "" {
			continue
		}
		if _, dup := seenTech[t]; dup {
			continue
		}
		seenTech[t] = struct{}{}
		technologies = append(technologies, t)
	}
	// Fingerprint library (seeded from ARL/fscan on first boot, then fully
	// operator-managed): hits join the same technology stream as the embedded
	// wappalyzer/httpx detections.
	if techMatcher != nil {
		for _, name := range techMatcher(attrs) {
			t := strings.TrimSpace(name)
			if t == "" {
				continue
			}
			if _, dup := seenTech[t]; dup {
				continue
			}
			seenTech[t] = struct{}{}
			technologies = append(technologies, t)
		}
	}
	for _, t := range technologies {
		out = append(out, asset.Finding{Type: asset.TypeTechnology, Value: t, Source: "http_probe"})
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelUsesTech,
			Target:   asset.Ref{Type: asset.TypeTechnology, Value: t},
		})
	}
	// cdn
	if r.CDN && r.CDNName != "" {
		cdn := strings.ToLower(r.CDNName)
		out = append(out, asset.Finding{Type: asset.TypeCDN, Value: cdn, Source: "http_probe"})
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelProtectedBy,
			Target:   asset.Ref{Type: asset.TypeCDN, Value: cdn},
		})
	}
	out = append(out, f)

	// Redirector asset: the original URL, marked with where it sends callers
	// (recovers the 3xx Location intel that follow_redirects hides) and edged
	// to the final URL. Keep its origin as a webapp too: alternate ports are
	// real listeners even when they redirect to the canonical site.
	if redirected {
		origin, originErr := asset.NormalizeOrigin(originalURL)
		if originErr == nil {
			out = append(out, asset.Finding{
				Type: asset.TypeWebApp, Value: origin, Source: "http_probe",
				Attrs: map[string]any{"redirect_to": effURL},
			})
		}
		ra := asset.Finding{
			Type:   asset.TypeURL,
			Value:  originalURL,
			Attrs:  map[string]any{"redirect_to": effURL},
			Source: "http_probe",
		}
		if originErr == nil {
			ra.Relations = append(ra.Relations, asset.FindingRelation{
				Relation: asset.RelBelongsTo,
				Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
			})
		}
		ra.Relations = append(ra.Relations, asset.FindingRelation{
			Relation: asset.RelRedirectsTo,
			Target:   asset.Ref{Type: asset.TypeURL, Value: effURL},
		})
		out = append(out, ra)
	}
	return out
}

// normalizeURLLoosely compares URLs ignoring a single trailing slash, so
// "https://host" and "https://host/" are treated as the same endpoint.
func normalizeURLLoosely(u string) string {
	return strings.TrimSuffix(strings.TrimSpace(u), "/")
}

// TLS reduces a TLS inspection result to a certificate asset (+issued_for host).
func TLS(r capability.TLSResult) []asset.Finding {
	fp := strings.ToLower(strings.TrimSpace(r.FingerprintSHA256))
	if fp == "" {
		return nil
	}
	attrs := map[string]any{
		"cn":          r.CN,
		"issuer_cn":   r.IssuerCN,
		"self_signed": r.SelfSigned,
		"expired":     r.Expired,
		"wildcard":    r.WildcardCert,
	}
	if len(r.SANs) > 0 {
		attrs["sans"] = r.SANs
	}
	if r.TLSVersion != "" {
		attrs["tls_version"] = r.TLSVersion
	}
	if r.JarmHash != "" {
		attrs["jarm"] = r.JarmHash
	}
	if !r.NotBefore.IsZero() {
		attrs["not_before"] = r.NotBefore.UTC().Format("2006-01-02T15:04:05Z")
	}
	if !r.NotAfter.IsZero() {
		attrs["not_after"] = r.NotAfter.UTC().Format("2006-01-02T15:04:05Z")
	}
	f := asset.Finding{
		Type:   asset.TypeCertificate,
		Value:  fp,
		Attrs:  attrs,
		Source: "tls_inspect",
	}
	if host := strings.ToLower(strings.TrimSpace(r.Host)); host != "" && !looksLikeIP(host) {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelIssuedFor,
			Target:   asset.Ref{Type: asset.TypeSubdomain, Value: host},
		})
	}
	return []asset.Finding{f}
}

func looksLikeIP(s string) bool {
	for _, c := range s {
		if (c >= '0' && c <= '9') || c == '.' || c == ':' {
			continue
		}
		return false
	}
	return true
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Fingerprint reduces a service fingerprint result to a non-HTTP service
// asset. HTTP-family protocols are dropped: http_probe + wappalyzergo own the
// web-service identity (ip/port/{http,https} assets, Technology findings) and
// the two engines must not race on conclusions.
func Fingerprint(r capability.FingerprintResult) []asset.Finding {
	if r.IP == "" || r.Port <= 0 {
		return nil
	}
	proto := strings.ToLower(strings.TrimSpace(r.Protocol))
	switch proto {
	case "":
		return nil
	case "http2":
		// fingerprintx reports the HTTP/2 protocol without its scheme; TLS
		// decides whether the service is https or http.
		if r.TLS {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	attrs := map[string]any{}
	if r.Version != "" {
		attrs["version"] = r.Version
	}
	if r.Banner != "" {
		attrs["banner"] = r.Banner
	}
	if r.Transport != "" {
		attrs["transport"] = r.Transport
	}
	if r.TLS {
		attrs["tls"] = true
	}
	f := asset.Finding{
		Type:   asset.TypeService,
		Value:  fmt.Sprintf("%s/%d/%s", r.IP, r.Port, proto),
		Attrs:  attrs,
		Source: "service_fingerprint",
		Relations: []asset.FindingRelation{{
			Relation: asset.RelListensOn,
			Target:   asset.Ref{Type: asset.TypeIP, Value: r.IP},
			Reversed: true, // edge: ip listens_on service
		}},
	}
	return []asset.Finding{f}
}
