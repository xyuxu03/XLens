package reduce

import (
	"fmt"
	"strings"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
)

func init() {
	Register("takeover", func(a any) []asset.Finding { return Takeover(a.(capability.TakeoverResult)) })
	Register("url_history", func(a any) []asset.Finding { return URLHistory(a.(capability.URLHistoryRecord)) })
	// sensitive_scan reuses the Secret reducer: RuleID as Kind, the raw
	// secret as the trusted internal Value, and the page body as evidence
	// content for the shared blob store.
	Register("sensitive_scan", func(a any) []asset.Finding { return Secret(a.(capability.SecretResult)) })
}

// Takeover reduces a takeover result. Only Status "confirmed" produces a
// finding — reused on the vulnerability reducer so takeover findings share
// the template@host value shape, the reversed has_vuln edge and the DB
// dedup path with nuclei results. not_vulnerable / inconclusive /
// wildcard_zone are never reported: "inconclusive" means probing failed
// and "wildcard_zone" means the zone's wildcard answers make CNAME
// conclusions unreliable.
func Takeover(r capability.TakeoverResult) []asset.Finding {
	if r.Status != "confirmed" || r.Finding == nil {
		return nil
	}
	f := r.Finding
	if strings.TrimSpace(f.Domain) == "" || strings.TrimSpace(f.Provider) == "" {
		return nil
	}
	templateID := "subdomain-takeover-" + f.Rule
	if templateID == "subdomain-takeover-" {
		templateID = "subdomain-takeover-" + f.Provider
	}
	attrs := map[string]any{
		"name":        "Subdomain takeover via " + f.Provider,
		"severity":    severityOr(f.Severity, "high"),
		"template_id": templateID,
		// type/category identify the detector class for UI grouping.
		"type":     "subdomain_takeover",
		"category": "subdomain_takeover",
	}
	if f.Rule != "" {
		attrs["rule"] = f.Rule
	}
	attrs["provider"] = f.Provider
	if f.Confidence != "" {
		attrs["confidence"] = f.Confidence
	}
	attrs["status"] = r.Status
	if len(f.Evidence) > 0 {
		attrs["evidence"] = f.Evidence
	}
	if f.CNAME != "" {
		attrs["cname"] = f.CNAME
	}
	if f.StatusCode != 0 {
		attrs["status_code"] = f.StatusCode
	}
	if f.ContentType != "" {
		attrs["content_type"] = f.ContentType
	}
	// matched_url: the URL whose response carried the evidence (falls back
	// to the probed domain for the has_vuln edge).
	matched := f.MatchedURL
	if matched == "" {
		matched = f.Domain
	}
	attrs["matched_url"] = matched

	subject := f.Domain
	ref := asset.Ref{Value: subject, Type: asset.TypeSubdomain}
	fOut := asset.Finding{
		Type:   asset.TypeVulnerability,
		Value:  fmt.Sprintf("%s@%s", templateID, subject),
		Attrs:  attrs,
		Source: "takeover",
	}
	fOut.Relations = append(fOut.Relations, asset.FindingRelation{
		Relation: asset.RelHasVuln,
		Target:   ref,
		Reversed: true,
	})
	return []asset.Finding{fOut}
}

func severityOr(sev, def string) string {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "high", "medium", "low":
		return strings.ToLower(sev)
	default:
		return def
	}
}

// URLHistory reduces one archived URL to a URL finding carrying the
// archive provenance (source/timestamp/status/mime). The URL is NOT
// verified alive — http_probe owns liveness; crawl/vuln only ever consume
// probe survivors, so this finding stays a candidate surface record.
func URLHistory(r capability.URLHistoryRecord) []asset.Finding {
	u := strings.TrimSpace(r.Normalized)
	if u == "" {
		u = strings.TrimSpace(r.Original)
	}
	if u == "" {
		return nil
	}
	attrs := map[string]any{"source": "url_history"}
	if r.Source != "" {
		attrs["archive_source"] = r.Source
	}
	if r.Timestamp != "" {
		attrs["timestamp"] = r.Timestamp
	}
	if r.Status != "" {
		attrs["status"] = r.Status
	}
	if r.MimeType != "" {
		attrs["mime"] = r.MimeType
	}
	f := asset.Finding{
		Type:   asset.TypeURL,
		Value:  u,
		Attrs:  attrs,
		Source: "url_history",
	}
	// Mirror the crawl reducer's web-app membership edge so archived URLs
	// join the same asset graph.
	if origin, err := asset.NormalizeOrigin(u); err == nil {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelBelongsTo,
			Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
		})
	}
	return []asset.Finding{f}
}

// urlHostOf extracts the lowercase host of a URL (best effort).
func urlHostOf(raw string) string {
	i := strings.Index(raw, "://")
	s := raw
	if i >= 0 {
		s = raw[i+3:]
	}
	if j := strings.IndexAny(s, "/?#"); j >= 0 {
		s = s[:j]
	}
	return strings.ToLower(strings.TrimSuffix(s, "."))
}
