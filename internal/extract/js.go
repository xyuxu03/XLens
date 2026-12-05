package extract

import (
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// jsRange marks source that must not feed the API-path fallback: request
// calls and constant declarations. A dynamic call fragment must never turn
// into a fabricated GET endpoint.
type jsRange struct{ start, end int }

type jsStaticParser struct {
	src        string
	base       *url.URL
	baseOrigin string
	consts     map[string]string
	ignored    []jsRange
	byKey      map[string]*Candidate
	order      []string
	metadata   JSParseMetadata
	diagSeen   map[string]bool
}

var jsConstDeclPattern = regexp.MustCompile(`(?m)\bconst\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*`)

// jsCallPattern is a request-shaped wrapper. The parser resolves only the
// argument expressions; it never evaluates code.
type jsCallPattern struct {
	name   string
	re     *regexp.Regexp
	method string
}

var jsCallPatterns = []jsCallPattern{
	{name: "fetch", re: regexp.MustCompile(`(?i)\bfetch\s*\(`)},
	{name: "axios", re: regexp.MustCompile(`(?i)\baxios\s*\.\s*(get|post|put|patch|delete|head|options)\s*\(`)},
	{name: "jquery", re: regexp.MustCompile(`(?i)\$\s*\.\s*(ajax|post|get|getJSON)\s*\(`)},
	{name: "xhr", re: regexp.MustCompile(`(?i)\.open\s*\(`)},
}

// bodyKeyRe reads object-literal keys inside a JSON body: {user: x, pass: y}.
var bodyKeyRe = regexp.MustCompile(`(?:^|[,{]\s*)([A-Za-z_$][A-Za-z0-9_$]*)\s*:`)

// apiPathPattern matches absolute API-looking path literals.
var apiPathPattern = regexp.MustCompile(`["'\x60](/(?:api|v[0-9]+|graphql|rest|rpc|services)[a-zA-Z0-9_\-/.{}?&=:]*)["'\x60]`)

const maxJSDiagnostics = 8

// mineJS extracts endpoint candidates from JavaScript source. Relative
// references are resolved against the JS file's own origin. Absolute HTTP(S)
// references are kept only when they stay on the same site (exact IP/localhost
// or the same registrable domain, including its subdomains); a different
// registrable domain is third-party chatter and is dropped. Query/path
// parameters come from the URL itself; body parameters come from fetch/axios
// object literals.
func mineJS(src, jsURL string) []Candidate {
	candidates, _ := mineJSDetailed(src, jsURL)
	return candidates
}

// mineJSDetailed keeps the legacy deterministic static mining as the single
// source of endpoint truth and adds parser coverage metadata. Dynamic request
// expressions are reported and never guessed into endpoints.
func mineJSDetailed(src, jsURL string) ([]Candidate, JSParseMetadata) {
	base, err := url.Parse(jsURL)
	if err != nil || base.Host == "" {
		return nil, JSParseMetadata{}
	}
	p := &jsStaticParser{
		src: src, base: base, baseOrigin: base.Scheme + "://" + base.Host,
		consts: map[string]string{}, byKey: map[string]*Candidate{}, diagSeen: map[string]bool{},
	}
	p.collectConstants()
	p.scanCalls()
	p.scanAPIPaths()
	out := make([]Candidate, 0, len(p.order))
	for _, key := range p.order {
		out = append(out, *p.byKey[key])
	}
	p.metadata.Candidates = len(out)
	return out, p.metadata
}

// ---------------------------------------------------------------------------
// Constants and static string expressions
// ---------------------------------------------------------------------------

func (p *jsStaticParser) collectConstants() {
	type declaration struct{ name, expr string }
	matches := jsConstDeclPattern.FindAllStringSubmatchIndex(p.src, -1)
	decls := make([]declaration, 0, len(matches))
	for _, m := range matches {
		start := m[1]
		end := p.expressionEnd(start)
		if end <= start {
			continue
		}
		name := p.src[m[2]:m[3]]
		decls = append(decls, declaration{name: name, expr: strings.TrimSpace(p.src[start:end])})
		p.ignored = append(p.ignored, jsRange{start: m[0], end: end})
	}
	// A fixed-point pass handles constants that refer to one another. Only
	// declarations whose expression resolves to a static string are stored.
	for range len(decls) {
		changed := false
		for _, d := range decls {
			if _, ok := p.consts[d.name]; ok {
				continue
			}
			if value, ok := p.resolveStaticString(d.expr); ok {
				p.consts[d.name] = value
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}

// expressionEnd returns the exclusive end of the expression starting at i.
// It stops at a top-level semicolon or newline, while respecting strings,
// templates and balanced brackets.
func (p *jsStaticParser) expressionEnd(i int) int {
	depth := 0
	for ; i < len(p.src); i++ {
		switch p.src[i] {
		case '\'', '"', '\x60':
			next := p.stringEnd(i, p.src[i])
			if next < 0 {
				return len(p.src)
			}
			i = next
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ';':
			if depth <= 0 {
				return i
			}
		case '\n', '\r':
			if depth <= 0 {
				return i
			}
		}
	}
	return len(p.src)
}

func (p *jsStaticParser) stringEnd(i int, quote byte) int {
	for j := i + 1; j < len(p.src); j++ {
		if p.src[j] == '\\' {
			j++
			continue
		}
		if p.src[j] == quote {
			return j
		}
	}
	return -1
}

func (p *jsStaticParser) resolveStaticString(expr string) (string, bool) {
	expr = strings.TrimSpace(expr)
	for hasOuterParens(expr) {
		expr = strings.TrimSpace(expr[1 : len(expr)-1])
	}
	if expr == "" {
		return "", false
	}
	parts, ok := splitJSTopLevel(expr, '+')
	if !ok {
		return "", false
	}
	var out strings.Builder
	for _, part := range parts {
		part = strings.TrimSpace(part)
		for hasOuterParens(part) {
			part = strings.TrimSpace(part[1 : len(part)-1])
		}
		if part == "" {
			return "", false
		}
		switch part[0] {
		case '\'', '"':
			value, ok := decodeJSQuoted(part)
			if !ok {
				return "", false
			}
			// Legacy quoted-template fixture compatibility: the legacy regex
			// miner accepted a template literal embedded in quotes. Keep that
			// static shape so existing bundles do not lose endpoints.
			if len(value) > 1 && value[0] == '\x60' && value[len(value)-1] == '\x60' {
				value, ok = p.resolveTemplate(value)
				if !ok {
					return "", false
				}
			}
			out.WriteString(value)
		case '\x60':
			value, ok := p.resolveTemplate(part)
			if !ok {
				return "", false
			}
			out.WriteString(value)
		default:
			switch {
			case jsIdentifier.MatchString(part):
				value, ok := p.consts[part]
				if !ok {
					return "", false
				}
				out.WriteString(value)
			case jsNumber.MatchString(part), part == "true", part == "false":
				out.WriteString(part)
			default:
				return "", false
			}
		}
	}
	return out.String(), true
}

func (p *jsStaticParser) resolveTemplate(expr string) (string, bool) {
	if len(expr) < 2 || expr[0] != '\x60' || expr[len(expr)-1] != '\x60' {
		return "", false
	}
	body := expr[1 : len(expr)-1]
	var out strings.Builder
	for i := 0; i < len(body); {
		if body[i] == '\\' {
			decoded, next, ok := decodeJSEscape(body, i)
			if !ok {
				return "", false
			}
			out.WriteString(decoded)
			i = next
			continue
		}
		if i+1 < len(body) && body[i] == '$' && body[i+1] == '{' {
			end := findMatchingJS(body, i+1)
			if end < 0 {
				return "", false
			}
			value, ok := p.resolveStaticString(body[i+2 : end])
			if !ok {
				return "", false
			}
			out.WriteString(value)
			i = end + 1
			continue
		}
		out.WriteByte(body[i])
		i++
	}
	return out.String(), true
}

var (
	jsIdentifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)
	jsNumber     = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
)

func hasOuterParens(expr string) bool {
	if len(expr) < 2 || expr[0] != '(' || expr[len(expr)-1] != ')' {
		return false
	}
	depth := 0
	for i := 0; i < len(expr); i++ {
		switch expr[i] {
		case '\'', '"', '\x60':
			end := staticStringEnd(expr, i, expr[i])
			if end < 0 {
				return false
			}
			i = end
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != len(expr)-1 {
				return false
			}
		}
	}
	return depth == 0
}

func staticStringEnd(src string, i int, quote byte) int {
	for j := i + 1; j < len(src); j++ {
		if src[j] == '\\' {
			j++
			continue
		}
		if src[j] == quote {
			return j
		}
	}
	return -1
}

func splitJSTopLevel(expr string, sep byte) ([]string, bool) {
	depth := 0
	quote := byte(0)
	start := 0
	out := make([]string, 0, 2)
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '\x60':
			quote = c
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ')' || c == ']' || c == '}':
			depth--
			if depth < 0 {
				return nil, false
			}
		case c == sep && depth == 0:
			out = append(out, expr[start:i])
			start = i + 1
		}
	}
	if quote != 0 || depth != 0 {
		return nil, false
	}
	return append(out, expr[start:]), true
}

func findMatchingJS(src string, open int) int {
	depth := 0
	quote := byte(0)
	for i := open; i < len(src); i++ {
		c := src[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '\x60':
			quote = c
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func decodeJSQuoted(expr string) (string, bool) {
	if len(expr) < 2 || (expr[0] != '\'' && expr[0] != '"') || expr[len(expr)-1] != expr[0] {
		return "", false
	}
	body := expr[1 : len(expr)-1]
	var out strings.Builder
	for i := 0; i < len(body); {
		if body[i] == '\\' {
			decoded, next, ok := decodeJSEscape(body, i)
			if !ok {
				return "", false
			}
			out.WriteString(decoded)
			i = next
			continue
		}
		if body[i] == expr[0] || body[i] == '\n' || body[i] == '\r' {
			return "", false
		}
		out.WriteByte(body[i])
		i++
	}
	return out.String(), true
}

func decodeJSEscape(src string, slash int) (string, int, bool) {
	if slash+1 >= len(src) {
		return "", slash, false
	}
	next := src[slash+1]
	switch next {
	case '\n':
		return "", slash + 2, true
	case '\r':
		if slash+2 < len(src) && src[slash+2] == '\n' {
			return "", slash + 3, true
		}
		return "", slash + 2, true
	case '0':
		return "\x00", slash + 2, true
	case 'n':
		return "\n", slash + 2, true
	case 'r':
		return "\r", slash + 2, true
	case 't':
		return "\t", slash + 2, true
	case 'b':
		return "\b", slash + 2, true
	case 'f':
		return "\f", slash + 2, true
	case 'v':
		return "\v", slash + 2, true
	case 'x', 'u':
		digits := 2
		if next == 'u' {
			digits = 4
		}
		if slash+2+digits > len(src) {
			return "", slash, false
		}
		value, err := strconv.ParseUint(src[slash+2:slash+2+digits], 16, 32)
		if err != nil {
			return "", slash, false
		}
		return string(rune(value)), slash + 2 + digits, true
	default:
		return string(next), slash + 2, true
	}
}

// ---------------------------------------------------------------------------
// Static request calls
// ---------------------------------------------------------------------------

func (p *jsStaticParser) scanCalls() {
	for _, pattern := range jsCallPatterns {
		for _, m := range pattern.re.FindAllStringSubmatchIndex(p.src, -1) {
			open := m[1] - 1
			if open < 0 || p.src[open] != '(' {
				continue
			}
			args, end := p.callArguments(open)
			if end <= open {
				continue
			}
			p.ignored = append(p.ignored, jsRange{start: m[0], end: end})
			p.handleCall(pattern, m, args)
		}
	}
}

func (p *jsStaticParser) callArguments(open int) ([]string, int) {
	depth := 0
	quote := byte(0)
	start := open + 1
	argsStart := start
	var args []string
	for i := open; i < len(p.src); i++ {
		c := p.src[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '\x60':
			quote = c
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ')' || c == ']' || c == '}':
			depth--
			if depth == 0 && c == ')' {
				raw := strings.TrimSpace(p.src[argsStart:i])
				if raw != "" {
					args = append(args, raw)
				}
				return args, i + 1
			}
		case c == ',' && depth == 1:
			raw := strings.TrimSpace(p.src[argsStart:i])
			if raw != "" {
				args = append(args, raw)
			}
			argsStart = i + 1
		}
	}
	return nil, open
}

func (p *jsStaticParser) handleCall(pattern jsCallPattern, m []int, args []string) {
	switch pattern.name {
	case "fetch":
		p.handleFetch(args)
	case "axios":
		p.handleAxios(m, args)
	case "jquery":
		p.handleJQuery(m, args)
	case "xhr":
		p.handleXHROpen(args)
	}
}

func (p *jsStaticParser) handleFetch(args []string) {
	if len(args) == 0 {
		p.dynamicCall("fetch_url_unresolved")
		return
	}
	ref, ok := p.resolveStaticString(args[0])
	if !ok {
		p.dynamicCall("fetch_url_unresolved")
		return
	}
	method := http.MethodGet
	if len(args) > 1 {
		if opts, ok := jsObjectProperties(args[1]); ok {
			if expr, ok := opts["method"]; ok {
				resolved, ok := p.resolveMethod(expr)
				if !ok {
					p.dynamicCall("fetch_method_unresolved")
					return
				}
				method = resolved
			}
			if expr, ok := opts["body"]; ok {
				if props, ok := p.stringifyBody(expr); ok {
					p.addCandidate(method, ref, bodyParamsFromObject(props))
				} else {
					p.diagnostic("fetch_body_unresolved")
				}
			}
		}
	}
	p.metadata.StaticCalls++
	p.addCandidate(method, ref, nil)
}

func (p *jsStaticParser) handleAxios(m []int, args []string) {
	if len(args) == 0 {
		p.dynamicCall("axios_url_unresolved")
		return
	}
	ref, ok := p.resolveStaticString(args[0])
	if !ok {
		p.dynamicCall("axios_url_unresolved")
		return
	}
	method := strings.ToUpper(p.src[m[2]:m[3]])
	var extra []Param
	if len(args) > 1 {
		props, ok := jsObjectProperties(args[1])
		if !ok {
			p.diagnostic("axios_body_unresolved")
		} else {
			extra = bodyParamsFromObject(props)
		}
	}
	p.metadata.StaticCalls++
	p.addCandidate(method, ref, extra)
}

func (p *jsStaticParser) handleJQuery(m []int, args []string) {
	if len(args) == 0 {
		p.dynamicCall("jquery_url_unresolved")
		return
	}
	wrapper := strings.ToLower(p.src[m[2]:m[3]])
	method := http.MethodGet
	if wrapper == "post" {
		method = http.MethodPost
	}
	refExpr := args[0]
	var extra []Param
	if wrapper == "ajax" {
		opts, ok := jsObjectProperties(refExpr)
		if !ok {
			p.dynamicCall("jquery_url_unresolved")
			return
		}
		expr, ok := opts["url"]
		if !ok {
			p.dynamicCall("jquery_url_unresolved")
			return
		}
		refExpr = expr
		if methodExpr, ok := opts["type"]; ok {
			resolved, ok := p.resolveMethod(methodExpr)
			if !ok {
				p.dynamicCall("jquery_method_unresolved")
				return
			}
			method = resolved
		}
	}
	ref, ok := p.resolveStaticString(refExpr)
	if !ok {
		p.dynamicCall("jquery_url_unresolved")
		return
	}
	if len(args) > 1 {
		props, ok := jsObjectProperties(args[1])
		if !ok {
			p.diagnostic("jquery_body_unresolved")
		} else {
			extra = bodyParamsFromObject(props)
		}
	}
	p.metadata.StaticCalls++
	p.addCandidate(method, ref, extra)
}

func (p *jsStaticParser) handleXHROpen(args []string) {
	if len(args) < 2 {
		p.dynamicCall("xhr_unresolved")
		return
	}
	method, ok := p.resolveMethod(args[0])
	if !ok {
		p.dynamicCall("xhr_method_unresolved")
		return
	}
	ref, ok := p.resolveStaticString(args[1])
	if !ok {
		p.dynamicCall("xhr_url_unresolved")
		return
	}
	p.metadata.StaticCalls++
	p.addCandidate(method, ref, nil)
}

func (p *jsStaticParser) resolveMethod(expr string) (string, bool) {
	value, ok := p.resolveStaticString(expr)
	if !ok {
		return "", false
	}
	method := strings.ToUpper(strings.TrimSpace(value))
	if !isHTTPMethod(method) {
		return "", false
	}
	return method, true
}

func (p *jsStaticParser) stringifyBody(expr string) (map[string]string, bool) {
	const call = "JSON.stringify"
	idx := strings.Index(strings.TrimSpace(expr), call)
	if idx < 0 {
		return nil, false
	}
	open := idx + len(call)
	for open < len(expr) && expr[open] != '(' {
		if !strings.ContainsRune(" \t\r\n", rune(expr[open])) {
			return nil, false
		}
		open++
	}
	for open < len(expr) && expr[open] != '{' {
		if expr[open] != '(' && !strings.ContainsRune(" \t\r\n", rune(expr[open])) {
			return nil, false
		}
		open++
	}
	if open >= len(expr) {
		return nil, false
	}
	end := findMatchingJS(expr, open)
	if end < 0 {
		return nil, false
	}
	return jsObjectProperties(expr[open : end+1])
}

func jsObjectProperties(obj string) (map[string]string, bool) {
	obj = strings.TrimSpace(obj)
	if len(obj) < 2 || obj[0] != '{' || obj[len(obj)-1] != '}' {
		return nil, false
	}
	props, ok := splitJSTopLevel(obj[1:len(obj)-1], ',')
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(props))
	for _, prop := range props {
		key, value, ok := strings.Cut(prop, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out[strings.Trim(key, `"'`)] = strings.TrimSpace(value)
	}
	return out, true
}

func bodyParamsFromObject(props map[string]string) []Param {
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	// sort has to be imported through the surrounding package only if needed;
	// this small fixed set avoids an extra import in this parser file.
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	out := make([]Param, 0, len(names))
	for _, name := range names {
		out = append(out, Param{Name: name, In: "body"})
	}
	return out
}

func (p *jsStaticParser) scanAPIPaths() {
	for _, m := range apiPathPattern.FindAllStringSubmatchIndex(p.src, -1) {
		if p.ignoredRange(m[0]) {
			continue
		}
		p.addCandidate(http.MethodGet, p.src[m[2]:m[3]], nil)
	}
}

func (p *jsStaticParser) ignoredRange(pos int) bool {
	for _, r := range p.ignored {
		if pos >= r.start && pos < r.end {
			return true
		}
	}
	return false
}

func (p *jsStaticParser) addCandidate(method, ref string, extra []Param) {
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" || !isHTTPMethod(method) {
		return
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return
	}
	u, ok := p.resolveRef(ref)
	if !ok {
		return
	}
	key := method + " " + u
	c, ok := p.byKey[key]
	if !ok {
		c = &Candidate{Method: method, URL: u, Source: SourceJS, Confidence: ConfidenceCandidate}
		for _, param := range queryParams(u) {
			mergeParam(c, param)
		}
		for _, param := range pathParams(u) {
			mergeParam(c, param)
		}
		p.byKey[key] = c
		p.order = append(p.order, key)
	}
	for _, param := range extra {
		mergeParam(c, param)
	}
}

// resolveRef resolves one static reference to an absolute endpoint URL.
//
// Relative references keep the legacy base-origin resolution. Only explicit
// absolute HTTP(S) references are widened: they must share the JS file's site
// under the same-site policy. Userinfo is rejected outright so a credential-
// bearing URL is never emitted; canonicalizeURL keeps the result valid and
// free of fragments/default ports.
func (p *jsStaticParser) resolveRef(ref string) (string, bool) {
	if strings.Contains(ref, "://") {
		parsed, err := url.Parse(ref)
		if err != nil || parsed.User != nil || !sameSiteAbsoluteRef(p.base, parsed) {
			return "", false
		}
		return canonicalizeURL(ref)
	}
	if !strings.HasPrefix(ref, "/") {
		return "", false
	}
	if i := strings.IndexAny(ref, "#"); i >= 0 {
		ref = ref[:i]
	}
	return p.baseOrigin + ref, true
}

// sameSiteAbsoluteRef reports whether an absolute HTTP(S) reference stays on
// the JS file's site. Exact IP literals and localhost match exactly; other
// hosts match when their registrable domain (eTLD+1, public-suffix aware) is
// the same. This keeps api.example.com reachable from www.example.com while
// dropping example.com.evil.com and other third parties.
func sameSiteAbsoluteRef(base, ref *url.URL) bool {
	if base == nil || ref == nil {
		return false
	}
	scheme := strings.ToLower(ref.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if ref.User != nil {
		return false
	}
	baseHost := normalizeCompareHost(base.Hostname())
	refHost := normalizeCompareHost(ref.Hostname())
	if baseHost == "" || refHost == "" {
		return false
	}
	if baseHost == refHost {
		return true
	}
	baseIP, baseErr := netip.ParseAddr(baseHost)
	refIP, refErr := netip.ParseAddr(refHost)
	baseIsIP, refIsIP := baseErr == nil, refErr == nil
	if baseIsIP || refIsIP {
		return baseIsIP && refIsIP && baseIP == refIP
	}
	// Single-label hosts (localhost, intranet names) are not registrable;
	// only an exact match above is safe.
	if !strings.Contains(baseHost, ".") || !strings.Contains(refHost, ".") {
		return false
	}
	baseSite, err := publicsuffix.EffectiveTLDPlusOne(baseHost)
	if err != nil {
		return false
	}
	refSite, err := publicsuffix.EffectiveTLDPlusOne(refHost)
	if err != nil {
		return false
	}
	return baseSite == refSite
}

// normalizeCompareHost lowercases a URL host and drops trailing dots (the FQDN
// form), so EXAMPLE.COM and example.com. compare equal.
func normalizeCompareHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	return strings.TrimRight(host, ".")
}

func (p *jsStaticParser) dynamicCall(reason string) {
	p.metadata.DynamicCalls++
	p.diagnostic(reason)
}

// diagnostic records bounded, value-free parser diagnostics. Reason strings
// are fixed identifiers; source bodies and expression values never ride them.
func (p *jsStaticParser) diagnostic(reason string) {
	if p.diagSeen[reason] {
		return
	}
	p.diagSeen[reason] = true
	if len(p.metadata.Diagnostics) >= maxJSDiagnostics {
		return
	}
	p.metadata.Diagnostics = append(p.metadata.Diagnostics, reason)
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
