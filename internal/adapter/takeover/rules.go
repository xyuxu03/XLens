package takeover

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Rule describes one provider fingerprint. A domain is only ever reported
// when its CNAME matches one of CNAMESuffixes AND the HTTP response
// satisfies the evidence fields; a rule without evidence fields is invalid.
//
// Rules are plain data: extend the default set by appending to
// Config.Rules, replace it wholesale, or parse a user-supplied JSON list
// with ParseRulesJSON.
type Rule struct {
	// Name identifies the rule in results; defaults to Provider.
	Name string
	// Provider is the affected service, e.g. "github-pages".
	Provider string
	// CNAMESuffixes are matched right-aligned on the CNAME target with a
	// dot boundary (CNAME == suffix or strings.HasSuffix("." + suffix)).
	// Entries are lowercased during validation. e.g. "github.io" matches
	// "team.github.io" but not "eviltgithub.io".
	CNAMESuffixes []string
	// StatusCodes restricts matching to these response statuses.
	// Empty means any status.
	StatusCodes []int
	// BodyAll: every listed string must appear in the body.
	BodyAll []string
	// BodyAny: at least one listed string must appear in the body
	// (ignored when empty). Combined with BodyAll with AND semantics.
	BodyAny []string
	// HeaderContains: for each entry the response header (canonical
	// lookup) must exist and contain the value.
	HeaderContains map[string]string
	// CaseSensitive disables the default case-insensitive matching of
	// body and header values.
	CaseSensitive bool
	// Severity of a confirmed takeover; defaults to SevHigh.
	Severity Severity
	// Confidence of the fingerprint itself; defaults to ConfHigh.
	Confidence Confidence
	// Notes documents the fingerprint and the usual claiming path.
	Notes string
}

// compiledRule is a validated Rule with normalised match data.
type compiledRule struct {
	Name       string
	Provider   string
	suffixes   []string // lowercased, dot-boundary suffixes
	statuses   []int
	bodyAll    []string
	bodyLower  []string // lowercased needles for case-insensitive mode
	bodyAny    []string
	anyLower   []string
	headers    []headerNeedle
	sens       bool
	Severity   Severity
	Confidence Confidence
}

type headerNeedle struct {
	name  string
	value string
	lower bool
}

// compileRules validates and normalises rules, preserving order.
func compileRules(rules []Rule) ([]compiledRule, error) {
	out := make([]compiledRule, 0, len(rules))
	for i, r := range rules {
		c, err := compileRule(r)
		if err != nil {
			return nil, fmt.Errorf("rule #%d (%s): %w", i, r.Name, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func compileRule(r Rule) (compiledRule, error) {
	provider := strings.TrimSpace(r.Provider)
	if provider == "" {
		return compiledRule{}, errors.New("provider is required")
	}
	name := strings.TrimSpace(r.Name)
	if name == "" {
		name = provider
	}
	if len(r.CNAMESuffixes) == 0 {
		return compiledRule{}, errors.New("at least one CNAME suffix is required")
	}
	suffixes := make([]string, 0, len(r.CNAMESuffixes))
	for _, s := range r.CNAMESuffixes {
		s = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "*.")))
		if s == "" {
			return compiledRule{}, errors.New("empty CNAME suffix")
		}
		if strings.Contains(s, "/") || strings.Contains(s, " ") {
			return compiledRule{}, fmt.Errorf("invalid CNAME suffix %q", s)
		}
		suffixes = append(suffixes, s)
	}
	for _, code := range r.StatusCodes {
		if code < 100 || code > 599 {
			return compiledRule{}, fmt.Errorf("invalid status code %d", code)
		}
	}
	if len(r.BodyAll) == 0 && len(r.BodyAny) == 0 && len(r.HeaderContains) == 0 {
		return compiledRule{}, errors.New("at least one body/header fingerprint is required (no evidence, no confirmed result)")
	}
	c := compiledRule{
		Name:       name,
		Provider:   provider,
		suffixes:   suffixes,
		statuses:   slices.Clone(r.StatusCodes),
		sens:       r.CaseSensitive,
		Severity:   r.Severity,
		Confidence: r.Confidence,
	}
	if c.Severity == "" {
		c.Severity = SevHigh
	}
	if c.Confidence == "" {
		c.Confidence = ConfHigh
	}
	for _, s := range r.BodyAll {
		if strings.TrimSpace(s) == "" {
			return compiledRule{}, errors.New("empty BodyAll fingerprint")
		}
		c.bodyAll = append(c.bodyAll, s)
		c.bodyLower = append(c.bodyLower, strings.ToLower(s))
	}
	for _, s := range r.BodyAny {
		if strings.TrimSpace(s) == "" {
			return compiledRule{}, errors.New("empty BodyAny fingerprint")
		}
		c.bodyAny = append(c.bodyAny, s)
		c.anyLower = append(c.anyLower, strings.ToLower(s))
	}
	for _, k := range sortedKeys(r.HeaderContains) {
		v := r.HeaderContains[k]
		if strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" {
			return compiledRule{}, errors.New("empty HeaderContains entry")
		}
		c.headers = append(c.headers, headerNeedle{name: k, value: v, lower: !r.CaseSensitive})
	}
	return c, nil
}

// matchesCNAME reports whether the rule's suffix list covers cname.
func (c *compiledRule) matchesCNAME(cname string) bool {
	for _, s := range c.suffixes {
		if cname == s || strings.HasSuffix(cname, "."+s) {
			return true
		}
	}
	return false
}

// match evaluates the HTTP evidence of one probe against the rule. It
// returns the matched evidence strings (or nil) and whether everything
// matched. A match always yields at least one evidence entry, so a confirmed
// result can never be evidence-free.
func (c *compiledRule) match(p *probe) ([]string, bool) {
	if p == nil || p.err != nil {
		return nil, false
	}
	if len(c.statuses) > 0 && !slices.Contains(c.statuses, p.status) {
		return nil, false
	}
	var ev []string
	hay := p.body
	if !c.sens {
		hay = lowerBytes(p.body)
	}
	for i, needle := range c.bodyAll {
		n := needle
		if !c.sens {
			n = c.bodyLower[i]
		}
		if !containsBytes(hay, []byte(n)) {
			return nil, false
		}
		ev = append(ev, fmt.Sprintf("body contains %q", needle))
	}
	if len(c.bodyAny) > 0 {
		any := false
		for i, needle := range c.bodyAny {
			n := needle
			if !c.sens {
				n = c.anyLower[i]
			}
			if containsBytes(hay, []byte(n)) {
				ev = append(ev, fmt.Sprintf("body contains %q", needle))
				any = true
			}
		}
		if !any {
			return nil, false
		}
	}
	for _, h := range c.headers {
		got := p.header.Get(h.name)
		if got == "" {
			return nil, false
		}
		a, b := got, h.value
		if h.lower {
			a, b = strings.ToLower(a), strings.ToLower(b)
		}
		if !strings.Contains(a, b) {
			return nil, false
		}
		ev = append(ev, fmt.Sprintf("header %q contains %q", h.name, h.value))
	}
	ev = append(ev, fmt.Sprintf("status %d", p.status))
	return ev, true
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// DefaultRules returns a small set of well-known, publicly documented
// provider fingerprints (see the community "can-i-take-over-xyz" list for
// the underlying facts). The list is intentionally short and conservative:
// only fingerprints with a clear public meaning are shipped, and custom
// rules should be added via Config.Rules rather than by inflating this
// default set.
func DefaultRules() []Rule {
	return []Rule{
		{
			Name:          "aws-s3",
			Provider:      "aws-s3",
			CNAMESuffixes: []string{"s3.amazonaws.com", "s3-website.us-east-1.amazonaws.com", "s3-website.eu-west-1.amazonaws.com"},
			StatusCodes:   []int{404},
			BodyAny:       []string{"NoSuchBucket", "The specified bucket does not exist"},
			Severity:      SevHigh,
			Confidence:    ConfHigh,
			Notes:         "Unclaimed S3 bucket; claim by creating a bucket with the CNAME's bucket name.",
		},
		{
			Name:          "github-pages",
			Provider:      "github-pages",
			CNAMESuffixes: []string{"github.io"},
			StatusCodes:   []int{404},
			BodyAll:       []string{"There isn't a GitHub Pages site here."},
			Severity:      SevHigh,
			Confidence:    ConfHigh,
			Notes:         "Unclaimed GitHub Pages site; claim by publishing a repo to the missing <user>.github.io project.",
		},
		{
			Name:          "heroku",
			Provider:      "heroku",
			CNAMESuffixes: []string{"herokuapp.com"},
			StatusCodes:   []int{404},
			BodyAny:       []string{"No such app", "There's nothing here, yet."},
			Severity:      SevHigh,
			Confidence:    ConfHigh,
			Notes:         "Unclaimed Heroku app; claim by registering the herokuapp.com hostname on a new app.",
		},
		{
			Name:          "azure-webapps",
			Provider:      "azure-webapps",
			CNAMESuffixes: []string{"azurewebsites.net"},
			BodyAll:       []string{"404 Web Site not found"},
			Severity:      SevHigh,
			Confidence:    ConfHigh,
			Notes:         "Deleted Azure Web App slot; claim by recreating the app/slot name.",
		},
		{
			Name:          "fastly",
			Provider:      "fastly",
			CNAMESuffixes: []string{"fastly.net"},
			BodyAll:       []string{"Fastly error: unknown domain"},
			Severity:      SevHigh,
			Confidence:    ConfMedium,
			Notes:         "Fastly serves no service for the domain; claimable if the domain can be re-registered on Fastly.",
		},
		{
			Name:          "vercel",
			Provider:      "vercel",
			CNAMESuffixes: []string{"vercel.app"},
			BodyAll:       []string{"DEPLOYMENT_NOT_FOUND"},
			Severity:      SevHigh,
			Confidence:    ConfHigh,
			Notes:         "Missing Vercel deployment; claim by deploying a project and adding the domain.",
		},
		{
			Name:          "shopify",
			Provider:      "shopify",
			CNAMESuffixes: []string{"myshopify.com"},
			StatusCodes:   []int{404},
			BodyAll:       []string{"Sorry, this shop is currently unavailable"},
			Severity:      SevHigh,
			Confidence:    ConfHigh,
			Notes:         "Unclaimed Shopify store; claim by registering the myshopify.com subdomain.",
		},
		{
			Name:          "surge-sh",
			Provider:      "surge-sh",
			CNAMESuffixes: []string{"surge.sh"},
			BodyAll:       []string{"project not found"},
			Severity:      SevHigh,
			Confidence:    ConfMedium,
			Notes:         "Generic body text, hence medium confidence; claim by publishing a Surge project with that name.",
		},
		{
			Name:          "bitbucket-cloud",
			Provider:      "bitbucket-cloud",
			CNAMESuffixes: []string{"bitbucket.io"},
			BodyAll:       []string{"Repository not found"},
			Severity:      SevHigh,
			Confidence:    ConfMedium,
			Notes:         "Generic body text, hence medium confidence; claim by restoring the bitbucket.io repo/site.",
		},
		{
			Name:          "zendesk",
			Provider:      "zendesk",
			CNAMESuffixes: []string{"zendesk.com"},
			BodyAll:       []string{"Help Center Closed"},
			Severity:      SevHigh,
			Confidence:    ConfHigh,
			Notes:         "Deactivated Zendesk help center; claim by re-registering the subdomain.",
		},
	}
}

// ParseRulesJSON decodes a user-supplied rule list (JSON array of Rule
// objects) and validates it the same way New validates Config.Rules.
// Unknown JSON fields are ignored so lists can carry extra metadata; the
// returned rules have Name/Severity/Confidence defaults filled in.
func ParseRulesJSON(data []byte) ([]Rule, error) {
	var rules []Rule
	if err := json.Unmarshal(data, &rules); err != nil {
		return nil, fmt.Errorf("takeover: parse rules: %w", err)
	}
	if len(rules) == 0 {
		return nil, errors.New("takeover: rule list is empty")
	}
	if _, err := compileRules(rules); err != nil {
		return nil, fmt.Errorf("takeover: %w", err)
	}
	for i := range rules {
		if strings.TrimSpace(rules[i].Name) == "" {
			rules[i].Name = strings.TrimSpace(rules[i].Provider)
		}
		if rules[i].Severity == "" {
			rules[i].Severity = SevHigh
		}
		if rules[i].Confidence == "" {
			rules[i].Confidence = ConfHigh
		}
	}
	return rules, nil
}

// DefaultClient builds an *http.Client suitable for injection into
// Config.Client. timeout <= 0 is clamped to 15s — a no-timeout client is
// never produced. The transport is plain: callers that enforce XLens
// scope/egress policy must wrap the returned Transport (or supply their own
// client) before handing it to New.
func DefaultClient(timeout time.Duration, maxRedirects int) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if maxRedirects <= 0 {
		maxRedirects = 10
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			MaxIdleConns:          100,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       60 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("takeover: stopped after %d redirects", maxRedirects)
			}
			return nil
		},
	}
}
