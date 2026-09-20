package extract

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// jsPatterns match common HTTP client calls in JS source. Each entry declares
// how to read method/URL from its submatches: "url" (single match = GET),
// "method-url" (m1=method, m2=url) or "url-method" (m1=url, m2=method).
// \x60 is a backtick (template literals).
type jsPattern struct {
	re    *regexp.Regexp
	shape string
}

var jsPatterns = []jsPattern{
	{regexp.MustCompile(`(?i)\bfetch\(\s*["'\x60]([^"'\x60\s]+)["'\x60]`), "url"},
	{regexp.MustCompile(`(?i)\baxios\.(get|post|put|patch|delete|head|options)\(\s*["'\x60]([^"'\x60\s]+)["'\x60]`), "method-url"},
	{regexp.MustCompile(`(?i)\$\.(?:ajax|post|get|getJSON)\(\s*\{\s*url\s*:\s*["'\x60]([^"'\x60\s]+)["'\x60]\s*,\s*type\s*:\s*["'\x60](\w+)["'\x60]`), "url-method"},
	{regexp.MustCompile(`(?i)\.open\(\s*["'\x60](\w+)["'\x60]\s*,\s*["'\x60]([^"'\x60\s]+)["'\x60]`), "method-url"},
}

// apiPathPattern matches absolute API-looking path literals.
var apiPathPattern = regexp.MustCompile(`["'\x60](/(?:api|v[0-9]+|graphql|rest|rpc|services)[a-zA-Z0-9_\-/.{}]*)["'\x60]`)

// mineJS extracts endpoint candidates from JavaScript source. References are
// resolved against the JS file's own origin; absolute URLs to other origins
// are dropped (cross-origin chatter is noise).
func mineJS(src, jsURL string) []Candidate {
	base, err := url.Parse(jsURL)
	if err != nil || base.Host == "" {
		return nil
	}
	baseOrigin := base.Scheme + "://" + base.Host
	seen := map[string]bool{}
	var out []Candidate
	emit := func(method, ref string) {
		method = strings.ToUpper(method)
		if method == "" || !isHTTPMethod(method) {
			method = http.MethodGet
		}
		if ref == "" {
			return
		}
		if strings.Contains(ref, "://") {
			if !strings.HasPrefix(ref, baseOrigin) {
				return
			}
			ref = strings.TrimPrefix(ref, baseOrigin)
		}
		if !strings.HasPrefix(ref, "/") {
			return
		}
		u := baseOrigin + ref
		k := method + " " + u
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, Candidate{Method: method, URL: u, Source: SourceJS, Confidence: ConfidenceCandidate})
	}
	for _, p := range jsPatterns {
		for _, m := range p.re.FindAllStringSubmatch(src, -1) {
			switch p.shape {
			case "url":
				emit(http.MethodGet, m[1])
			case "method-url":
				emit(m[1], m[2])
			case "url-method":
				emit(m[2], m[1])
			}
		}
	}
	for _, m := range apiPathPattern.FindAllStringSubmatch(src, -1) {
		emit(http.MethodGet, m[1])
	}
	return out
}
