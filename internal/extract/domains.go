package extract

import (
	"context"
	"net/http"
	"regexp"
	"strings"
)

// Domain is one subdomain candidate mined from a fetched body (JS/HTML):
// the hostname discovered in the content, From is the asset URL it was
// mined from. This mirrors ARL's WebInfoHunter domain extraction: JS files
// often reference sibling subdomains (API endpoints, CDN hosts, internal
// services) that are not in any passive-source database.
type Domain struct {
	Host string `json:"host"`
	From string `json:"from,omitempty"`
}

// domainRe matches hostname-like patterns in JS/HTML content. It looks for
// fully-qualified domain names (at least two labels, a valid TLD-ish suffix)
// that appear in string literals, URLs, or host references. The regex is
// deliberately broad (recall-oriented) — downstream scope filtering removes
// out-of-scope hits.
var domainRe = regexp.MustCompile(`(?i)(?:["'(\s=:/])([a-z0-9](?:[a-z0-9\-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9\-]{0,61}[a-z0-9])?){1,3}\.[a-z]{2,24})(?:["')\s/:])`)

// commonFalsePositives are labels that produce noise but no real subdomains.
var commonFalsePositives = map[string]bool{
	"example.com": true, "example.org": true, "example.net": true,
	"localhost": true, "domain.com": true, "yourdomain": true,
	"mydomain": true, "test.com": true, "sample.com": true,
	"w3.org": true, "schema.org": true, "w3c.org": true,
}

// mineDomains extracts subdomain candidates from a fetched body, deduplicated
// by hostname. Only hostnames with at least 2 labels before the TLD are kept
// (e.g. api.example.com, dev.internal.corp.net), filtering bare TLDs and
// single-label hosts.
func mineDomains(src, fromURL string) []Domain {
	seen := map[string]bool{}
	var out []Domain
	for _, m := range domainRe.FindAllStringSubmatch(src, -1) {
		host := strings.ToLower(strings.TrimSpace(m[1]))
		if host == "" || seen[host] {
			continue
		}
		// Must have at least one dot (i.e. subdomain.something, not just TLD).
		labels := strings.Split(host, ".")
		if len(labels) < 3 { // e.g. "example.com" = 2 labels = not a subdomain
			continue
		}
		// Skip common false positives.
		bareTLD := strings.Join(labels[len(labels)-2:], ".")
		if commonFalsePositives[bareTLD] || commonFalsePositives[host] {
			continue
		}
		seen[host] = true
		out = append(out, Domain{Host: host, From: fromURL})
	}
	return out
}

// RunDomains fetches the JavaScript assets among the crawl records (same fetch
// helper as RunSecrets) and mines subdomain candidates from their bodies. This
// is the XLens equivalent of ARL's WebInfoHunter domain extraction: newly
// discovered subdomains are fed back into the resolve stage via a feedback edge,
// growing the asset graph beyond what passive sources and brute force found.
func RunDomains(ctx context.Context, client *http.Client, req Request) []Domain {
	seen := map[string]bool{}
	docs := documentIndex(documentsForRequest(ctx, client, req))
	var out []Domain
	for _, r := range req.Records {
		if ctx.Err() != nil {
			break
		}
		if r.URL == "" {
			continue
		}
		for _, src := range r.InlineJS {
			out = append(out, mineDomains(src, r.URL)...)
		}
		if !isJSAsset(r.URL) || seen[r.URL] {
			continue
		}
		seen[r.URL] = true
		doc, ok := docs[r.URL]
		if !ok {
			continue
		}
		out = append(out, mineDomains(string(doc.Body), r.URL)...)
	}
	return out
}
