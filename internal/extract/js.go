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

// Body-bearing calls are mined separately so a request keeps its method and
// JSON body field names (the parameter surface).
var (
	fetchBodyPattern = regexp.MustCompile(`(?is)\bfetch\(\s*["'\x60]([^"'\x60\s]+)["'\x60]\s*,\s*\{[^{}]{0,800}?\bbody\s*:\s*JSON\.stringify\(\s*\{([^{}]*)\}`)
	axiosBodyPattern = regexp.MustCompile(`(?is)\baxios\.(post|put|patch)\(\s*["'\x60]([^"'\x60\s]+)["'\x60]\s*,\s*\{([^{}]*)\}`)
	fetchMethodPat   = regexp.MustCompile(`(?is)\bfetch\(\s*["'\x60]([^"'\x60\s]+)["'\x60]\s*,\s*\{[^{}]{0,500}?\bmethod\s*:\s*["'\x60](\w+)`)
)

// bodyKeyRe reads object-literal keys inside a JSON body: {user: x, pass: y}.
var bodyKeyRe = regexp.MustCompile(`(?:^|[,{]\s*)([A-Za-z_$][A-Za-z0-9_$]*)\s*:`)

// apiPathPattern matches absolute API-looking path literals.
var apiPathPattern = regexp.MustCompile(`["'\x60](/(?:api|v[0-9]+|graphql|rest|rpc|services)[a-zA-Z0-9_\-/.{}:]*)["'\x60]`)

// mineJS extracts endpoint candidates from JavaScript source. References are
// resolved against the JS file's own origin; absolute URLs to other origins
// are dropped (cross-origin chatter is noise). Query/path parameters come from
// the URL itself; body parameters come from fetch/axios object literals.
func mineJS(src, jsURL string) []Candidate {
	base, err := url.Parse(jsURL)
	if err != nil || base.Host == "" {
		return nil
	}
	baseOrigin := base.Scheme + "://" + base.Host
	byKey := map[string]*Candidate{}
	var order []string

	add := func(method, ref string, extra []Param) {
		method = strings.ToUpper(strings.TrimSpace(method))
		if method == "" || !isHTTPMethod(method) {
			method = http.MethodGet
		}
		ref = strings.TrimSpace(ref)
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
		if i := strings.IndexAny(ref, "#"); i >= 0 {
			ref = ref[:i]
		}
		u := baseOrigin + ref
		k := method + " " + u
		c, ok := byKey[k]
		if !ok {
			c = &Candidate{Method: method, URL: u, Source: SourceJS, Confidence: ConfidenceCandidate}
			for _, p := range queryParams(u) {
				mergeParam(c, p)
			}
			for _, p := range pathParams(u) {
				mergeParam(c, p)
			}
			byKey[k] = c
			order = append(order, k)
		}
		for _, p := range extra {
			mergeParam(c, p)
		}
	}

	for _, p := range jsPatterns {
		for _, m := range p.re.FindAllStringSubmatch(src, -1) {
			switch p.shape {
			case "url":
				add(http.MethodGet, m[1], nil)
			case "method-url":
				add(m[1], m[2], nil)
			case "url-method":
				add(m[2], m[1], nil)
			}
		}
	}
	for _, m := range fetchMethodPat.FindAllStringSubmatch(src, -1) {
		add(m[2], m[1], nil)
	}
	for _, m := range fetchBodyPattern.FindAllStringSubmatch(src, -1) {
		add(http.MethodPost, m[1], bodyParams(m[2]))
	}
	for _, m := range axiosBodyPattern.FindAllStringSubmatch(src, -1) {
		add(m[1], m[2], bodyParams(m[3]))
	}
	for _, m := range apiPathPattern.FindAllStringSubmatch(src, -1) {
		add(http.MethodGet, m[1], nil)
	}

	out := make([]Candidate, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out
}

func mergeParam(c *Candidate, p Param) {
	if p.Name == "" {
		return
	}
	for _, existing := range c.Params {
		if existing.Name == p.Name && existing.In == p.In {
			return
		}
	}
	c.Params = append(c.Params, p)
}

func bodyParams(block string) []Param {
	seen := map[string]bool{}
	var out []Param
	for _, m := range bodyKeyRe.FindAllStringSubmatch(block, -1) {
		name := m[1]
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, Param{Name: name, In: "body"})
	}
	return out
}

func pathParams(rawURL string) []Param {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	var out []Param
	seen := map[string]bool{}
	for _, seg := range strings.Split(u.Path, "/") {
		name := ""
		switch {
		case strings.HasPrefix(seg, ":") && len(seg) > 1:
			name = seg[1:]
		case strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") && len(seg) > 2:
			name = seg[1 : len(seg)-1]
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, Param{Name: name, In: "path"})
	}
	return out
}
