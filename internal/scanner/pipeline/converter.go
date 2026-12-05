package pipeline

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// ConvertFunc transforms a batch of strongly typed records.
type ConvertFunc func(items []json.RawMessage) ([]json.RawMessage, error)

// Converter is an explicit, registered, unit-testable stage edge.
type Converter struct {
	Name string
	From InputKind
	To   InputKind
	Fn   ConvertFunc
}

var converters = map[string]Converter{}

func register(c Converter) { converters[c.Name] = c }

// ConverterByName looks up a converter.
func ConverterByName(name string) (Converter, bool) {
	c, ok := converters[name]
	return c, ok
}

// ConverterNames lists registered converter names.
func ConverterNames() []string {
	out := make([]string, 0, len(converters))
	for name := range converters {
		out = append(out, name)
	}
	return out
}

func decodeAll[T any](items []json.RawMessage) ([]T, error) {
	out := make([]T, 0, len(items))
	for _, raw := range items {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func encodeAll[T any](in []T) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(in))
	for _, v := range in {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// SchemesForPort returns the HTTP schemes to try for an open port.
func SchemesForPort(port int, tls bool) []string {
	switch {
	case tls || port == 443 || port == 8443 || port == 9443:
		return []string{"https"}
	case port == 80 || port == 8080 || port == 8000 || port == 8888 || port == 3000:
		return []string{"http"}
	default:
		return []string{"http", "https"}
	}
}

// hostPortURL builds a URL, omitting default ports and bracketing IPv6.
func hostPortURL(scheme, host string, port int) string {
	if (scheme == "http" && port == 80) || (scheme == "https" && port == 443) {
		port = 0
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	if port == 0 {
		return scheme + "://" + host
	}
	return scheme + "://" + host + ":" + strconv.Itoa(port)
}

func init() {
	register(Converter{Name: "targets_to_resolve_names", From: InputTargets, To: InputResolveNames, Fn: targetsToResolveNames})
	register(Converter{Name: "targets_to_port_targets", From: InputTargets, To: InputPortTargets, Fn: targetsToPortTargets})
	register(Converter{Name: "targets_to_probe_targets", From: InputTargets, To: InputProbeTargets, Fn: targetsToProbeTargets})
	register(Converter{Name: "targets_to_probe_urls", From: InputTargets, To: InputProbeTargets, Fn: targetsToProbeURLs})
	register(Converter{Name: "targets_to_tls_hosts", From: InputTargets, To: InputTLSHosts, Fn: targetsToTLSHosts})
	register(Converter{Name: "targets_to_crawl_roots", From: InputTargets, To: InputCrawlRoots, Fn: targetsToCrawlRoots})
	register(Converter{Name: "targets_to_crawl_records", From: InputTargets, To: InputCrawlRecords, Fn: targetsToCrawlRecords})
	register(Converter{Name: "targets_to_vuln_targets", From: InputTargets, To: InputVulnTargets, Fn: targetsToVulnTargets})
	register(Converter{Name: "targets_to_fuzz_roots", From: InputTargets, To: InputFuzzRoots, Fn: targetsToFuzzRoots})
	register(Converter{Name: "subdomain_records_to_resolve_names", From: InputSubdomainRecords, To: InputResolveNames, Fn: subdomainRecordsToResolveNames})
	register(Converter{Name: "resolve_records_to_port_targets", From: InputResolveRecords, To: InputPortTargets, Fn: resolveRecordsToPortTargets})
	register(Converter{Name: "resolve_records_to_asn_targets", From: InputResolveRecords, To: InputASNTargets, Fn: resolveRecordsToASNTargets})
	register(Converter{Name: "port_records_to_probe_targets", From: InputPortRecords, To: InputProbeTargets, Fn: portRecordsToProbeTargets})
	register(Converter{Name: "port_records_to_tls_hosts", From: InputPortRecords, To: InputTLSHosts, Fn: portRecordsToTLSHosts})
	register(Converter{Name: "probe_records_to_tls_hosts", From: InputProbeRecords, To: InputTLSHosts, Fn: probeRecordsToTLSHosts})
	register(Converter{Name: "probe_records_to_crawl_roots", From: InputProbeRecords, To: InputCrawlRoots, Fn: probeRecordsToCrawlRoots})
	register(Converter{Name: "probe_records_to_crawl_records", From: InputProbeRecords, To: InputCrawlRecords, Fn: probeRecordsToCrawlRecords})
	register(Converter{Name: "probe_records_to_fuzz_roots", From: InputProbeRecords, To: InputFuzzRoots, Fn: probeRecordsToFuzzRoots})
	register(Converter{Name: "probe_records_to_vuln_targets", From: InputProbeRecords, To: InputVulnTargets, Fn: probeRecordsToVulnTargets})
	register(Converter{Name: "crawl_records_to_vuln_targets", From: InputCrawlRecords, To: InputVulnTargets, Fn: crawlRecordsToVulnTargets})
	register(Converter{Name: "tls_records_to_resolve_names", From: InputTLSRecords, To: InputResolveNames, Fn: tlsRecordsToResolveNames})
	register(Converter{Name: "domain_records_to_resolve_names", From: InputDomainRecords, To: InputResolveNames, Fn: domainRecordsToResolveNames})
	register(Converter{Name: "api_records_to_probe_targets", From: InputDomainRecords, To: InputProbeTargets, Fn: apiRecordsToProbeTargets})
	register(Converter{Name: "resolve_records_to_probe_targets", From: InputResolveRecords, To: InputProbeTargets, Fn: resolveRecordsToProbeTargets})
	register(Converter{Name: "resolve_records_to_tls_hosts", From: InputResolveRecords, To: InputTLSHosts, Fn: resolveRecordsToTLSHosts})
	register(Converter{Name: "archive_records_to_probe_targets", From: InputArchiveRecords, To: InputProbeTargets, Fn: archiveRecordsToProbeTargets})
	register(Converter{Name: "probe_records_to_sensitive_targets", From: InputProbeRecords, To: InputProbeTargets, Fn: probeRecordsToSensitiveTargets})
	register(Converter{Name: "crawl_records_to_sensitive_targets", From: InputCrawlRecords, To: InputProbeTargets, Fn: crawlRecordsToSensitiveTargets})
	register(Converter{Name: "service_records_to_brute_targets", From: InputServiceRecords, To: InputBruteTargets, Fn: serviceRecordsToBruteTargets})
}

func targetsToResolveNames(items []json.RawMessage) ([]json.RawMessage, error) {
	ts, err := decodeAll[model.Target](items)
	if err != nil {
		return nil, err
	}
	var out []model.ResolveName
	for _, t := range ts {
		if t.Type == model.TargetDomain || t.Type == model.TargetSubdomain {
			out = append(out, model.ResolveName{Name: t.Value})
		}
	}
	return encodeAll(out)
}

func targetsToPortTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	ts, err := decodeAll[model.Target](items)
	if err != nil {
		return nil, err
	}
	var out []model.PortTarget
	for _, t := range ts {
		switch t.Type {
		case model.TargetIP, model.TargetCIDR, model.TargetIPRange, model.TargetDomain, model.TargetSubdomain:
			out = append(out, model.PortTarget{Host: t.Value})
		case model.TargetURL:
			if h := urlHost(t.Value); h != "" {
				out = append(out, model.PortTarget{Host: h})
			}
		}
	}
	return encodeAll(out)
}

func targetsToProbeTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	ts, err := decodeAll[model.Target](items)
	if err != nil {
		return nil, err
	}
	var out []model.ProbeTarget
	for _, t := range ts {
		switch t.Type {
		case model.TargetURL:
			out = append(out, model.ProbeTarget{URL: t.Value})
		case model.TargetDomain, model.TargetSubdomain, model.TargetIP:
			out = append(out, model.ProbeTarget{URL: hostPortURL("http", t.Value, 80)})
			out = append(out, model.ProbeTarget{URL: hostPortURL("https", t.Value, 443)})
		}
	}
	return encodeAll(out)
}

// targetsToProbeURLs preserves explicit URL targets, including their path and
// query. Domain/IP targets use resolved/port-derived probes instead, avoiding
// duplicate default-port requests in fixed recipes.
func targetsToProbeURLs(items []json.RawMessage) ([]json.RawMessage, error) {
	ts, err := decodeAll[model.Target](items)
	if err != nil {
		return nil, err
	}
	var out []model.ProbeTarget
	for _, t := range ts {
		if t.Type == model.TargetURL {
			out = append(out, model.ProbeTarget{URL: t.Value})
		}
	}
	return encodeAll(out)
}

func targetsToTLSHosts(items []json.RawMessage) ([]json.RawMessage, error) {
	ts, err := decodeAll[model.Target](items)
	if err != nil {
		return nil, err
	}
	var out []model.TLSHost
	for _, t := range ts {
		switch t.Type {
		case model.TargetDomain, model.TargetSubdomain, model.TargetIP:
			out = append(out, model.TLSHost{Host: t.Value, Port: 443})
		case model.TargetURL:
			host, port := urlHostPort(t.Value, 443)
			if host != "" {
				out = append(out, model.TLSHost{Host: host, Port: port})
			}
		}
	}
	return encodeAll(out)
}

func targetsToCrawlRoots(items []json.RawMessage) ([]json.RawMessage, error) {
	ts, err := decodeAll[model.Target](items)
	if err != nil {
		return nil, err
	}
	var out []model.CrawlRoot
	for _, t := range ts {
		switch t.Type {
		case model.TargetURL:
			out = append(out, model.CrawlRoot{URL: t.Value})
		case model.TargetDomain, model.TargetSubdomain, model.TargetIP:
			out = append(out, model.CrawlRoot{URL: hostPortURL("https", t.Value, 443)})
		}
	}
	return encodeAll(out)
}

// targetsToCrawlRecords is the fixed api_extract pipeline edge. It preserves
// ONLY explicit URL targets — with their exact path and query — so deterministic
// JS/API collection never expands a domain into unrequested roots. StatusCode
// stays zero: this edge carries operator intent to fetch, not a fabricated
// crawl observation.
func targetsToCrawlRecords(items []json.RawMessage) ([]json.RawMessage, error) {
	ts, err := decodeAll[model.Target](items)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(ts))
	var out []model.CrawlRecord
	for _, t := range ts {
		if t.Type != model.TargetURL || t.Value == "" || seen[t.Value] {
			continue
		}
		seen[t.Value] = true
		out = append(out, model.CrawlRecord{URL: t.Value, Method: http.MethodGet})
	}
	return encodeAll(out)
}

func targetsToVulnTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	ts, err := decodeAll[model.Target](items)
	if err != nil {
		return nil, err
	}
	var out []model.VulnTarget
	for _, t := range ts {
		switch t.Type {
		case model.TargetURL, model.TargetDomain, model.TargetSubdomain, model.TargetIP:
			out = append(out, model.VulnTarget{Target: t.Value})
		}
	}
	return encodeAll(out)
}

func targetsToFuzzRoots(items []json.RawMessage) ([]json.RawMessage, error) {
	ts, err := decodeAll[model.Target](items)
	if err != nil {
		return nil, err
	}
	var out []model.FuzzRoot
	for _, t := range ts {
		switch t.Type {
		case model.TargetURL:
			out = append(out, model.FuzzRoot{URL: t.Value})
		case model.TargetDomain, model.TargetSubdomain, model.TargetIP:
			out = append(out, model.FuzzRoot{URL: hostPortURL("http", t.Value, 80)})
			out = append(out, model.FuzzRoot{URL: hostPortURL("https", t.Value, 443)})
		}
	}
	return encodeAll(out)
}

func subdomainRecordsToResolveNames(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.SubdomainRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.ResolveName
	for _, r := range recs {
		if r.Host != "" {
			out = append(out, model.ResolveName{Name: r.Host})
		}
	}
	return encodeAll(out)
}

func resolveRecordsToPortTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ResolveRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.PortTarget
	for _, r := range recs {
		for _, ip := range r.IPs {
			if ip != "" {
				// Carry the resolved name alongside the IP: the port scan
				// runs against the IP, but probe/TLS stages need the name
				// for SNI and Host-header correctness.
				out = append(out, model.PortTarget{Host: ip, Name: r.Name})
			}
		}
	}
	return encodeAll(out)
}

func resolveRecordsToASNTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ResolveRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.IPTarget
	for _, r := range recs {
		for _, ip := range r.IPs {
			if ip != "" {
				out = append(out, model.IPTarget{IP: ip})
			}
		}
	}
	return encodeAll(out)
}

func portRecordsToProbeTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.PortRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.ProbeTarget
	for _, r := range recs {
		if r.IP == "" || r.Port <= 0 {
			continue
		}
		// Prefer the DNS name over the bare IP: https://name:port carries
		// proper SNI and Host headers, while https://IP:port fails the TLS
		// handshake on name-vhost deployments and drops the site entirely.
		host := r.Host
		if host == "" {
			host = r.IP
		}
		for _, scheme := range SchemesForPort(r.Port, r.TLS) {
			out = append(out, model.ProbeTarget{URL: hostPortURL(scheme, host, r.Port)})
		}
	}
	return encodeAll(out)
}

func portRecordsToTLSHosts(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.PortRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.TLSHost
	for _, r := range recs {
		if r.IP == "" || r.Port <= 0 {
			continue
		}
		if !r.TLS && !isTLSPort(r.Port) {
			continue
		}
		// Prefer the DNS name for TLS SNI; bare-IP handshakes fail on
		// name-vhost deployments and yield no certificate (→ no SANs).
		host := r.Host
		if host == "" {
			host = r.IP
		}
		out = append(out, model.TLSHost{Host: host, Port: r.Port})
	}
	return encodeAll(out)
}

func probeRecordsToTLSHosts(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ProbeRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.TLSHost
	for _, r := range recs {
		if r.URL == "" || (!r.TLS && !strings.HasPrefix(r.URL, "https://")) {
			continue
		}
		host, port := urlHostPort(r.URL, 443)
		if host != "" {
			out = append(out, model.TLSHost{Host: host, Port: port})
		}
	}
	return encodeAll(out)
}

func probeRecordsToCrawlRoots(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ProbeRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.CrawlRoot
	for _, r := range recs {
		// Skip 5xx (gateway errors / dead hosts returning a default page)
		// and 000 (no response) — crawling a 502 page yields zero useful
		// endpoints and wastes a crawl budget slot.
		if r.URL != "" && r.StatusCode > 0 && r.StatusCode < 500 {
			out = append(out, model.CrawlRoot{URL: r.URL})
		}
	}
	return encodeAll(out)
}

func probeRecordsToCrawlRecords(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ProbeRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.CrawlRecord
	for _, r := range recs {
		// Keep 401/403 pages: their HTML/JS often still exposes the app's
		// endpoint surface. Drop 5xx and no-response entries.
		if r.URL != "" && r.StatusCode > 0 && r.StatusCode < 500 {
			out = append(out, model.CrawlRecord{URL: r.URL, StatusCode: r.StatusCode})
		}
	}
	return encodeAll(out)
}

func probeRecordsToFuzzRoots(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ProbeRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.FuzzRoot
	for _, r := range recs {
		// Skip 5xx (gateway errors / dead hosts) and 000 (no response) —
		// fuzzing a 502 error page produces massive false positives because
		// every path returns the same error body with a 200-ish code.
		if r.URL != "" && r.StatusCode > 0 && r.StatusCode < 500 {
			out = append(out, model.FuzzRoot{URL: r.URL})
		}
	}
	return encodeAll(out)
}

func probeRecordsToVulnTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ProbeRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.VulnTarget
	for _, r := range recs {
		// Skip 5xx (gateway errors / dead hosts) and 000 (no response).
		// Running nuclei against a 502 error page is the #1 source of
		// false positives: the error body matches thousands of exposure
		// templates that look for "generic 200 response with keywords".
		// 401/403 are kept — auth-bypass / default-login templates need them.
		if r.URL != "" && r.StatusCode > 0 && r.StatusCode < 500 {
			out = append(out, model.VulnTarget{Target: r.URL})
		}
	}
	return encodeAll(out)
}

// crawlRecordsToVulnTargets feeds crawl-discovered URLs to the vulnerability
// scan. These carry query parameters, so nuclei DAST/fuzzing templates have
// something to fuzz — the parameterized input xray-style injection checks need
// (probe roots alone rarely do). Live responses only (status > 0).
func crawlRecordsToVulnTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.CrawlRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.VulnTarget
	seen := make(map[string]bool, len(recs))
	for _, r := range recs {
		// Skip 5xx (gateway errors) — same rationale as probeRecordsToVulnTargets.
		if r.URL == "" || r.StatusCode <= 0 || r.StatusCode >= 500 || seen[r.URL] {
			continue
		}
		seen[r.URL] = true
		out = append(out, model.VulnTarget{Target: r.URL})
	}
	return encodeAll(out)
}

// tlsRecordsToResolveNames turns TLS inspection records (certificate SANs and
// CN) back into resolve names — the SAN feedback edge (architecture §8.1).
func tlsRecordsToResolveNames(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.TLSRecord](items)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []model.ResolveName
	add := func(name string) {
		name = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(name, ".")))
		// Wildcard SANs (*.example.com) would poison resolve jobs with
		// idna-invalid names; the meaningful resolvable name is the parent
		// domain (audit P0-3).
		name = strings.TrimPrefix(name, "*.")
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, model.ResolveName{Name: name})
	}
	for _, r := range recs {
		for _, san := range r.SANs {
			add(san)
		}
		add(r.CN)
	}
	return encodeAll(out)
}

// domainRecordsToResolveNames turns JS-mined domain records (from the
// api_extract stage's domain harvesting) back into resolve names — the WIH
// domain feedback edge (P2-1, ARL WebInfoHunter equivalent). Newly discovered
// subdomains from JS content are fed back into the resolve stage, growing
// the asset graph beyond passive sources and brute force.
func domainRecordsToResolveNames(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.DomainRecord](items)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []model.ResolveName
	for _, r := range recs {
		name := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(r.Host, ".")))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, model.ResolveName{Name: name})
	}
	return encodeAll(out)
}

// apiRecordProbe is the discriminating shape of one record in the
// api_extract stage's output bucket. The stage's contract kind is
// domain_records, but its sink physically emits a MIX of record shapes:
// EndpointRecord (method+url), JSDocumentResult (url+body_hash),
// DomainRecord (host) and — when secrets were not pinned off —
// SecretRecord. The probe struct carries every discriminator field so an
// Endpoint can be recognized without mistaking the others for one.
type apiRecordProbe struct {
	Method   string `json:"method"`
	URL      string `json:"url"`
	Host     string `json:"host"`
	BodyHash string `json:"body_hash"`
}

// isEndpointRecord reports whether a bucket record is an endpoint candidate:
// it carries the EndpointRecord's method+url pair and none of the fields that
// identify a JSDocument (body_hash) or a mined Domain (host).
func (r apiRecordProbe) isEndpointRecord() bool {
	return r.Method != "" && r.URL != "" && r.Host == "" && r.BodyHash == ""
}

// safeEndpointURL validates an endpoint candidate as an execution target:
// HTTP(S) only, with an authority and WITHOUT embedded credentials — a
// userinfo component (https://user:pass@host/…) must never become a probe
// target, neither as an injection channel nor as a leaked secret carrier.
func safeEndpointURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	if u.User != nil {
		return "", false
	}
	return u.String(), true
}

// apiRecordsToProbeTargets turns the api_extract stage's endpoint candidates
// into http_probe liveness targets (the bounded, one-shot api feedback edge).
// The converter deliberately ignores every non-endpoint record in the bucket
// — JS documents and mined domains feed resolve via their own converters —
// and drops empty, non-HTTP(S) and credential-bearing URLs. Dedup is stable
// on the exact URL string: stage batches can overlap across jobs, and the
// first-seen order must not depend on map iteration.
//
// A bucket with zero endpoint candidates converts to an empty slice, so the
// scheduler materializes no api_http jobs at all.
func apiRecordsToProbeTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[apiRecordProbe](items)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(recs))
	var out []model.ProbeTarget
	for _, r := range recs {
		if !r.isEndpointRecord() {
			continue
		}
		u, ok := safeEndpointURL(r.URL)
		if !ok || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, model.ProbeTarget{URL: u})
	}
	return encodeAll(out)
}

func isTLSPort(port int) bool {
	switch port {
	case 443, 2083, 2087, 2096, 8443, 9443, 4443, 10443:
		return true
	}
	return false
}

func urlHost(raw string) string {
	h, _ := urlHostPort(raw, 0)
	return h
}

func urlHostPort(raw string, def int) (string, int) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", 0
	}
	host := u.Hostname()
	if host == "" {
		return "", 0
	}
	port := def
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	return host, port
}

// resolveRecordsToProbeTargets maps resolved hosts (name + at least one IP)
// to direct HTTP probes on common origin and CDN alternate web ports — the
// "web discovery without port scanning" path (ADR 0009). Every probe keeps
// the resolved DNS name so shared-IP vhosts receive the correct Host and SNI.
func resolveRecordsToProbeTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ResolveRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.ProbeTarget
	for _, r := range recs {
		if len(r.IPs) == 0 || r.Name == "" {
			continue // unresolvable names cannot be probed
		}
		for _, p := range []struct {
			scheme string
			port   int
		}{
			{"http", 80}, {"https", 443}, {"http", 8080}, {"https", 8443},
			{"http", 2082}, {"https", 2083}, {"http", 2086}, {"https", 2087},
			{"http", 2096}, {"http", 8880},
		} {
			out = append(out, model.ProbeTarget{URL: hostPortURL(p.scheme, r.Name, p.port)})
		}
	}
	return encodeAll(out)
}

// resolveRecordsToTLSHosts maps resolved hosts to TLS inspection targets on
// port 443 (ADR 0009 tls/subdomain strategies).
func resolveRecordsToTLSHosts(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ResolveRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.TLSHost
	for _, r := range recs {
		if len(r.IPs) == 0 || r.Name == "" {
			continue
		}
		out = append(out, model.TLSHost{Host: r.Name, Port: 443})
	}
	return encodeAll(out)
}

// archiveRecordsToProbeTargets maps archived URLs to http_probe targets.
// The archive stage already normalized and de-duplicated the URLs (adapter),
// but stage batches can overlap across jobs, so the converter dedupes again
// on the normalized form. The probe decides liveness — archive URLs are
// never crawl/vuln targets until they came back alive here.
func archiveRecordsToProbeTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ArchiveRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.ProbeTarget
	seen := make(map[string]bool, len(recs))
	for _, r := range recs {
		u := strings.TrimSpace(r.URL)
		if u == "" {
			u = strings.TrimSpace(r.Original)
		}
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, model.ProbeTarget{URL: u})
	}
	return encodeAll(out)
}

// sensitiveSkipExtensions lists obviously binary/media asset types that
// cannot carry text secrets: fetching them would be rejected by the page
// fetcher (binary content type) and skipped by the engine anyway.
var sensitiveSkipExtensions = map[string]struct{}{
	"png": {}, "jpg": {}, "jpeg": {}, "gif": {}, "svg": {}, "ico": {}, "webp": {},
	"bmp": {}, "tiff": {}, "tif": {}, "avif": {}, "heic": {},
	"woff": {}, "woff2": {}, "ttf": {}, "eot": {}, "otf": {},
	"mp4": {}, "mp3": {}, "avi": {}, "mov": {}, "webm": {}, "flv": {}, "wmv": {},
	"m4a": {}, "aac": {}, "wav": {}, "ogg": {}, "mkv": {},
	"zip": {}, "gz": {}, "tgz": {}, "tar": {}, "rar": {}, "7z": {}, "bz2": {}, "xz": {},
}

// sensitiveFetchable reports whether a URL can plausibly carry scannable
// text: not an obvious media/archive extension.
func sensitiveFetchable(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(u.Path)), ".")
	if ext == "" {
		return true
	}
	_, skip := sensitiveSkipExtensions[ext]
	return !skip
}

// probeRecordsToSensitiveTargets maps LIVE probe results (a response was
// received, no 5xx gateway noise) into sensitive-scan targets. Archived
// URLs reach here only after http_probe confirmed them alive.
func probeRecordsToSensitiveTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ProbeRecord](items)
	if err != nil {
		return nil, err
	}
	return sensitiveTargets(func(yield func(url string) bool) {
		for _, r := range recs {
			if r.URL == "" || r.StatusCode <= 0 || r.StatusCode >= 500 {
				continue
			}
			if !yield(r.URL) {
				return
			}
		}
	})
}

// crawlRecordsToSensitiveTargets maps crawl observations with a live
// response into sensitive-scan targets (same liveness rule as the crawl
// roots converter: 401/403 pages kept — their bodies leak secrets too).
func crawlRecordsToSensitiveTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.CrawlRecord](items)
	if err != nil {
		return nil, err
	}
	return sensitiveTargets(func(yield func(url string) bool) {
		for _, r := range recs {
			if r.URL == "" || r.StatusCode <= 0 || r.StatusCode >= 500 {
				continue
			}
			if !yield(r.URL) {
				return
			}
		}
	})
}

// sensitiveTargets dedupes candidate URLs and drops non-text asset types.
func sensitiveTargets(iter func(yield func(url string) bool)) ([]json.RawMessage, error) {
	var out []model.ProbeTarget
	seen := map[string]bool{}
	iter(func(u string) bool {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] || !sensitiveFetchable(u) {
			return true
		}
		seen[u] = true
		out = append(out, model.ProbeTarget{URL: u})
		return true
	})
	return encodeAll(out)
}

// serviceRecordsToBruteTargets maps identified services into brute targets.
// fingerprintx's scheme-less "http2" is resolved like the fingerprint reducer
// does (TLS decides http vs https); records without a protocol or port are
// dropped, and the (host, port, service) tuple is deduped stably — stage
// batches can overlap across jobs and the first-seen order must not depend on
// map iteration. Unmapped service names are carried through: the brute
// adapter owns the protocol table and skips them with a debug log.
func serviceRecordsToBruteTargets(items []json.RawMessage) ([]json.RawMessage, error) {
	recs, err := decodeAll[model.ServiceRecord](items)
	if err != nil {
		return nil, err
	}
	var out []model.BruteTarget
	seen := make(map[string]bool, len(recs))
	for _, r := range recs {
		if r.IP == "" || r.Port <= 0 {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(r.Protocol))
		if proto == "" {
			continue
		}
		if proto == "http2" {
			if r.TLS {
				proto = "https"
			} else {
				proto = "http"
			}
		}
		key := r.IP + "/" + strconv.Itoa(r.Port) + "/" + proto
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, model.BruteTarget{Host: r.IP, Port: r.Port, Service: proto})
	}
	return encodeAll(out)
}
