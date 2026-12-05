package reduce

import (
	"fmt"
	"strings"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
)

func init() {
	Register("crawl", func(a any) []asset.Finding { return Crawl(a.(capability.CrawlResult)) })
	Register("runtime_crawl", func(a any) []asset.Finding { return Crawl(a.(capability.CrawlResult)) })
	Register("vuln_scan", func(a any) []asset.Finding { return Vuln(a.(capability.VulnResult)) })
	Register("asn_resolve", func(a any) []asset.Finding { return ASN(a.(capability.ASNRecord)) })
	// generate emits candidates that are unverified until the resolve stage
	// runs; they are stage outputs only, never findings.
	Register("generate", func(any) []asset.Finding { return nil })
	// api_extract candidates become Endpoint assets; the merger additionally
	// upserts the canonical endpoint table (M6). JS document results share the
	// same sink and dispatch here so bodies flow through the normal
	// emit → reduce → merger path.
	Register("api_extract", func(a any) []asset.Finding {
		switch r := a.(type) {
		case capability.ExtractCandidate:
			return APIExtract(r)
		case capability.JSDocumentResult:
			return JSDocument(r)
		default:
			return nil
		}
	})
	// secret_extract candidates become Secret assets (kind + value + the
	// webapp they were mined from).
	Register("secret_extract", func(a any) []asset.Finding { return Secret(a.(capability.SecretResult)) })
	// domain_extract (P2-1, ARL WebInfoHunter equivalent): subdomains mined
	// from JS/HTML content become Subdomain findings with source "js_domain".
	// They are also stage outputs fed back to resolve via a feedback edge.
	Register("domain_extract", func(a any) []asset.Finding { return DomainExtract(a.(capability.DomainResult)) })
	// fuzz (ffuf): each matched path becomes a candidate Endpoint finding
	// (source=fuzz, confidence=candidate — a non-error status is not proof
	// the endpoint is interesting, only that it exists) plus a URL finding
	// and its webapp origin edge.
	Register("fuzz", func(a any) []asset.Finding { return Fuzz(a.(capability.FuzzResult)) })
}

// APIExtract reduces an extractor candidate to an Endpoint finding keyed
// "METHOD URL" with a belongs_to edge on the webapp origin.
func APIExtract(r capability.ExtractCandidate) []asset.Finding {
	u := strings.TrimSpace(r.URL)
	if u == "" || !strings.Contains(u, "://") {
		return nil
	}
	method := strings.ToUpper(strings.TrimSpace(r.Method))
	if method == "" {
		method = "GET"
	}
	attrs := map[string]any{
		"confidence": r.Confidence,
		"source":     r.Source,
	}
	if r.From != "" {
		attrs["from"] = r.From
	}
	if r.ContentType != "" {
		attrs["content_type"] = r.ContentType
	}
	if r.StatusCode > 0 {
		attrs["status_code"] = r.StatusCode
	}
	if len(r.Params) > 0 {
		attrs["params"] = r.Params
	}
	f := asset.Finding{
		Type:   asset.TypeEndpoint,
		Value:  method + " " + u,
		Attrs:  attrs,
		Source: r.Source,
	}
	if origin, err := asset.NormalizeOrigin(u); err == nil {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelBelongsTo,
			Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
		})
	}
	return []asset.Finding{f}
}

// JSDocument reduces one fetched JavaScript response to a URL finding. The
// raw source is attached as Content so the existing merger persists it in the
// shared content_blob store; persisted attrs carry only the body hash.
func JSDocument(r capability.JSDocumentResult) []asset.Finding {
	u := strings.TrimSpace(r.URL)
	if u == "" || !strings.Contains(u, "://") {
		return nil
	}
	attrs := map[string]any{"source": "js_document"}
	if r.ContentType != "" {
		attrs["content_type"] = r.ContentType
	}
	if r.StatusCode > 0 {
		attrs["status_code"] = r.StatusCode
	}
	if r.BodyHash != "" {
		attrs["body_hash"] = r.BodyHash
	}
	size := r.Size
	if size == 0 {
		size = len(r.Body)
	}
	if size > 0 {
		attrs["size"] = size
	}
	if r.StaticCalls > 0 {
		attrs["static_calls"] = r.StaticCalls
	}
	if r.DynamicCalls > 0 {
		attrs["dynamic_calls"] = r.DynamicCalls
	}
	if r.Candidates > 0 {
		attrs["candidates"] = r.Candidates
	}
	if len(r.Diagnostics) > 0 {
		attrs["diagnostics"] = append([]string(nil), r.Diagnostics...)
	}
	f := asset.Finding{
		Type: asset.TypeURL, Value: u, Attrs: attrs, Source: "js_document",
	}
	if len(r.Body) > 0 {
		hash := asset.ContentHash(r.Body)
		attrs["body_hash"] = hash
		f.Content = &asset.FindingContent{Hash: hash, ContentType: r.ContentType, Body: r.Body}
	}
	if origin, err := asset.NormalizeOrigin(u); err == nil {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelBelongsTo,
			Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
		})
	}
	return []asset.Finding{f}
}

// Secret reduces a mined secret to a Secret finding: the value is the raw
// match, the kind/from/context ride the attrs, and the finding belongs to
// the webapp whose asset it was mined from.
func Secret(r capability.SecretResult) []asset.Finding {
	v := strings.TrimSpace(r.Value)
	if v == "" || r.Kind == "" {
		return nil
	}
	attrs := map[string]any{
		"kind": r.Kind,
	}
	if r.Confidence != "" {
		attrs["confidence"] = r.Confidence
	}
	if r.Risk != "" {
		attrs["risk"] = r.Risk
	}
	if r.From != "" {
		attrs["from"] = r.From
	}
	if r.Context != "" {
		attrs["context"] = r.Context
	}
	// Sensitive-scan provenance (empty on the api_extract path): the
	// detector rule identity and evidence hashes ride the finding so the
	// console can show WHY a secret matched without re-running the engine.
	if r.RuleID != "" {
		attrs["rule_id"] = r.RuleID
	}
	if r.Severity != "" {
		attrs["severity"] = r.Severity
	}
	if r.EvidenceHash != "" {
		attrs["evidence_hash"] = r.EvidenceHash
	}
	if r.BodyHash != "" {
		attrs["body_hash"] = r.BodyHash
	}
	if r.DetectorSource != "" {
		attrs["detector_source"] = r.DetectorSource
	}
	// The raw Value is the trusted-internal finding value (the viewer masks
	// it); Content is the raw evidence body — the merger persists it into
	// the shared blob store and strips it from the persisted JSON.
	var content *asset.FindingContent
	if r.Content != nil && len(r.Content.Body) > 0 {
		hash := r.Content.Hash
		if hash == "" {
			hash = asset.ContentHash(r.Content.Body)
		}
		content = &asset.FindingContent{Hash: hash, ContentType: r.Content.ContentType, Body: r.Content.Body}
		if r.BodyHash == "" {
			attrs["body_hash"] = hash
		}
	}
	f := asset.Finding{
		Type:    asset.TypeSecret,
		Value:   v,
		Attrs:   attrs,
		Source:  firstNonEmpty(r.Source, "js"),
		Content: content,
	}
	if origin, err := asset.NormalizeOrigin(r.From); err == nil && origin != "" {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelBelongsTo,
			Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
		})
	}
	return []asset.Finding{f}
}

// Crawl reduces a crawl result to a URL finding (source-tagged). Endpoint
// extraction is M6; the URL asset plus its attrs is the M4 surface.
func Crawl(r capability.CrawlResult) []asset.Finding {
	u := strings.TrimSpace(r.URL)
	if u == "" {
		return nil
	}
	attrs := map[string]any{}
	if r.Method != "" {
		attrs["method"] = r.Method
	}
	if r.Tag != "" {
		attrs["tag"] = r.Tag
	}
	if r.Source != "" {
		attrs["source"] = r.Source
	}
	if r.StatusCode > 0 {
		attrs["status_code"] = r.StatusCode
	}
	f := asset.Finding{
		Type:   asset.TypeURL,
		Value:  u,
		Attrs:  attrs,
		Source: firstNonEmpty(r.Source, "crawl"),
	}
	if origin, err := asset.NormalizeOrigin(u); err == nil {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelBelongsTo,
			Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
		})
	}
	for _, tech := range r.Technologies {
		t := strings.ToLower(strings.TrimSpace(tech))
		if t == "" {
			continue
		}
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelUsesTech,
			Target:   asset.Ref{Type: asset.TypeTechnology, Value: t},
		})
	}
	return []asset.Finding{f}
}

// Vuln reduces a vulnerability result to a Vulnerability finding keyed
// template@host with a reversed has_vuln edge on the affected subject.
func Vuln(r capability.VulnResult) []asset.Finding {
	if r.TemplateID == "" || r.Host == "" {
		return nil
	}
	attrs := map[string]any{
		"name":        r.Name,
		"severity":    strings.ToLower(r.Severity),
		"template_id": r.TemplateID,
	}
	if r.Type != "" {
		attrs["type"] = r.Type
	}
	if len(r.Tags) > 0 {
		attrs["tags"] = r.Tags
	}
	// 触发 URL（matched_url 优先，兜底用 Host）
	matched := r.MatchedAt
	if matched == "" {
		matched = r.Host
	}
	if matched != "" {
		attrs["matched_url"] = matched
	}
	if r.CURLCommand != "" {
		attrs["curl"] = r.CURLCommand
	}
	if len(r.Extracted) > 0 {
		attrs["extracted"] = r.Extracted
	}
	if r.IP != "" {
		attrs["ip"] = r.IP
	}
	// 漏洞详情（P0：让用户认识漏洞）
	if r.Description != "" {
		attrs["description"] = r.Description
	}
	if len(r.Reference) > 0 {
		attrs["reference"] = r.Reference
	}
	if r.CVEID != "" {
		attrs["cve"] = r.CVEID
	}
	if r.CWEID != "" {
		attrs["cwe"] = r.CWEID
	}
	if r.CVSSScore != "" {
		attrs["cvss"] = r.CVSSScore
	}
	if r.TemplateURL != "" {
		attrs["template_url"] = r.TemplateURL
	}
	if r.MatcherName != "" {
		attrs["matcher"] = r.MatcherName
	}
	if r.Request != "" {
		attrs["request"] = r.Request
	}
	if r.Response != "" {
		attrs["response"] = r.Response
	}
	// Non-nuclei detector detail (takeover): keep the provider/rule/
	// confidence/status/evidence trail so the user can act on the finding
	// without re-running the check.
	if r.Provider != "" {
		attrs["provider"] = r.Provider
	}
	if r.Rule != "" {
		attrs["rule"] = r.Rule
	}
	if r.Confidence != "" {
		attrs["confidence"] = r.Confidence
	}
	if r.Status != "" {
		attrs["status"] = r.Status
	}
	if len(r.Evidence) > 0 {
		attrs["evidence"] = r.Evidence
	}
	f := asset.Finding{
		Type:   asset.TypeVulnerability,
		Value:  fmt.Sprintf("%s@%s", r.TemplateID, r.Host),
		Attrs:  attrs,
		Source: "vuln_scan",
	}
	subject := strings.TrimSpace(r.MatchedAt)
	if subject == "" {
		subject = r.Host
	}
	ref := asset.Ref{Value: subject}
	if strings.Contains(subject, "://") {
		ref.Type = asset.TypeURL
	} else if ipLike(subject) {
		ref.Type = asset.TypeIP
	} else {
		ref.Type = asset.TypeSubdomain
	}
	f.Relations = append(f.Relations, asset.FindingRelation{
		Relation: asset.RelHasVuln,
		Target:   ref,
		Reversed: true, // edge: subject has_vuln vulnerability
	})
	return []asset.Finding{f}
}

// ASN reduces an ASN record to an ASN finding plus CIDR findings for each
// announced prefix (cidr announced_by asn).
func ASN(r capability.ASNRecord) []asset.Finding {
	if r.ASN == 0 {
		return nil
	}
	attrs := map[string]any{}
	if r.Org != "" {
		attrs["org"] = r.Org
	}
	if r.Country != "" {
		attrs["country"] = r.Country
	}
	if r.Registry != "" {
		attrs["registry"] = r.Registry
	}
	asn := asset.Finding{
		Type:   asset.TypeASN,
		Value:  fmt.Sprintf("AS%d", r.ASN),
		Attrs:  attrs,
		Source: "asn_resolve",
	}
	out := []asset.Finding{asn}
	for _, p := range r.Prefixes {
		if p == "" {
			continue
		}
		c := asset.Finding{
			Type:   asset.TypeCIDR,
			Value:  p,
			Source: "asn_resolve",
			Relations: []asset.FindingRelation{{
				Relation: asset.RelAnnouncedBy,
				Target:   asset.Ref{Type: asset.TypeASN, Value: asn.Value},
			}},
		}
		out = append(out, c)
	}
	return out
}

func ipLike(s string) bool {
	for _, c := range s {
		if (c >= '0' && c <= '9') || c == '.' || c == ':' || c == '/' {
			continue
		}
		return false
	}
	return true
}

// Fuzz reduces an ffuf matched path to a candidate Endpoint finding (source
// tagged "fuzz", confidence "candidate" — a non-error status proves the path
// exists but not that it is interesting) plus a URL finding and a belongs_to
// edge on the webapp origin.
func Fuzz(r capability.FuzzResult) []asset.Finding {
	u := strings.TrimSpace(r.URL)
	if u == "" || !strings.Contains(u, "://") {
		return nil
	}
	origin, oerr := asset.NormalizeOrigin(u)
	if oerr != nil || origin == "" {
		return []asset.Finding{{
			Type: asset.TypeEndpoint, Value: "GET " + u,
			Attrs:  map[string]any{"source": "fuzz", "confidence": "candidate", "status_code": r.StatusCode},
			Source: "fuzz",
		}}
	}
	attrs := map[string]any{
		"source":     "fuzz",
		"confidence": "candidate",
	}
	if r.StatusCode > 0 {
		attrs["status_code"] = r.StatusCode
	}
	if r.ContentLength > 0 {
		attrs["content_length"] = r.ContentLength
	}
	if r.ContentType != "" {
		attrs["content_type"] = r.ContentType
	}
	if r.RedirectLocation != "" {
		attrs["redirect"] = r.RedirectLocation
	}
	endpoint := asset.Finding{
		Type:   asset.TypeEndpoint,
		Value:  "GET " + u,
		Attrs:  attrs,
		Source: "fuzz",
	}
	urlf := asset.Finding{Type: asset.TypeURL, Value: u, Source: "fuzz"}
	urlf.Relations = append(urlf.Relations, asset.FindingRelation{
		Relation: asset.RelBelongsTo,
		Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
	})
	return []asset.Finding{
		{Type: asset.TypeWebApp, Value: origin, Source: "fuzz"},
		urlf,
		endpoint,
	}
}
