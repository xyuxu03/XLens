// Package extract implements the M6 endpoint/API extractor registry
// (architecture §9, ADR 0004): every extractor outputs a unified
// EndpointCandidate{Source, Confidence}; candidates are merged, deduplicated
// and upserted into the endpoint table. The engine is pure Go (no PD): it
// fetches over plain net/http and parses OpenAPI/GraphQL/JS/HTML fixtures.
//
// Confidence ladder: authoritative (openapi, graphql — reachable specs are
// the only "full API" source), candidate (katana, js, form), weak (response).
package extract

import (
	"context"
	"net/http"
	"sort"
	"strings"
)

// Confidence levels (architecture §9).
const (
	ConfidenceAuthoritative = "authoritative"
	ConfidenceCandidate     = "candidate"
	ConfidenceWeak          = "weak"
)

// Sources.
const (
	SourceOpenAPI  = "openapi"
	SourceGraphQL  = "graphql"
	SourceKatana   = "katana"
	SourceJS       = "js"
	SourceForm     = "form"
	SourceManual   = "manual"
	SourceResponse = "response"
)

// Param is one endpoint parameter.
type Param struct {
	Name string `json:"name"`
	In   string `json:"in,omitempty"` // query|path|body|header
	Type string `json:"type,omitempty"`
}

// Candidate is the unified extractor output.
type Candidate struct {
	Method      string  `json:"method"`
	URL         string  `json:"url"`
	Params      []Param `json:"params,omitempty"`
	ContentType string  `json:"content_type,omitempty"`
	StatusCode  int     `json:"status_code,omitempty"`
	Source      string  `json:"source"`
	Confidence  string  `json:"confidence"`
	// From is the asset URL the candidate was mined from (the JS file, the
	// HTML page, the spec document) — endpoint provenance.
	From string `json:"from,omitempty"`
}

// Form is a parsed HTML form carried by a crawl record.
type Form struct {
	Method     string   `json:"method,omitempty"`
	Action     string   `json:"action,omitempty"`
	Enctype    string   `json:"enctype,omitempty"`
	Parameters []string `json:"parameters,omitempty"`
}

// Record is a crawled URL observation (model.CrawlRecord mapped in).
type Record struct {
	URL        string `json:"url"`
	Method     string `json:"method,omitempty"`
	StatusCode int    `json:"status_code,omitempty"`
	Forms      []Form `json:"forms,omitempty"`
	// InlineJS carries <script> bodies found on the page (page records only).
	// They are mined with the page URL as the resolution base, so a SPA that
	// ships its routes in an inline bundle still yields endpoints.
	InlineJS []string `json:"inline_js,omitempty"`
}

// Request is the extractor input: the webapp origins to probe for specs and
// the crawl records to mine.
type Request struct {
	Origins []string `json:"origins,omitempty"`
	// Sites are live roots to fetch directly (HTML + scripts). The adapter
	// augments Records with what it discovers, so every extractor sees the
	// same expanded record set.
	Sites   []string `json:"sites,omitempty"`
	Records []Record `json:"records"`
}

// Gates control which extractors run (policy-driven; GraphQL introspection is
// off by default, architecture §9).
type Gates struct {
	OpenAPI  bool
	GraphQL  bool
	JS       bool
	Forms    bool
	Response bool
}

// DefaultGates enables everything except GraphQL introspection.
func DefaultGates() Gates {
	return Gates{OpenAPI: true, GraphQL: false, JS: true, Forms: true, Response: true}
}

// Extractor mines endpoint candidates from a request.
type Extractor interface {
	Name() string
	Extract(ctx context.Context, client *http.Client, req Request, emit func(Candidate) error) error
}

var registry = map[string]Extractor{}

// Register adds an extractor to the registry (init-time).
func Register(e Extractor) { registry[e.Name()] = e }

// ByName returns a registered extractor.
func ByName(name string) (Extractor, bool) {
	e, ok := registry[name]
	return e, ok
}

// Names lists registered extractors.
func Names() []string {
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Run executes the enabled extractors, swallowing per-extractor errors (an
// unreachable spec must not kill the stage), and returns the merged,
// deduplicated candidate list.
func Run(ctx context.Context, client *http.Client, req Request, gates Gates) []Candidate {
	order := []string{SourceOpenAPI, SourceGraphQL, SourceKatana, SourceJS, SourceForm, SourceResponse}
	enabled := map[string]bool{
		SourceOpenAPI:  gates.OpenAPI,
		SourceGraphQL:  gates.GraphQL,
		SourceKatana:   true, // crawl records are already local; always mined
		SourceJS:       gates.JS,
		SourceForm:     gates.Forms,
		SourceResponse: gates.Response,
	}
	var all []Candidate
	for _, name := range order {
		e, ok := registry[name]
		if !ok || !enabled[name] {
			continue
		}
		_ = e.Extract(ctx, client, req, func(c Candidate) error {
			all = append(all, c)
			return nil
		})
		if ctx.Err() != nil {
			break
		}
	}
	return Merge(all)
}

// mergeRank orders confidence levels: authoritative wins.
func mergeRank(c string) int {
	switch c {
	case ConfidenceAuthoritative:
		return 0
	case ConfidenceCandidate:
		return 1
	default:
		return 2
	}
}

// Merge deduplicates candidates by (method, canonical URL), keeping the
// highest confidence and unioning params.
func Merge(in []Candidate) []Candidate {
	type key struct{ method, url string }
	best := map[key]Candidate{}
	order := make([]key, 0, len(in))
	for _, c := range in {
		c.Method = strings.ToUpper(strings.TrimSpace(c.Method))
		if c.Method == "" {
			c.Method = http.MethodGet
		}
		c.URL = strings.TrimSpace(c.URL)
		if c.URL == "" || !strings.Contains(c.URL, "://") {
			continue
		}
		k := key{c.Method, c.URL}
		cur, seen := best[k]
		if !seen {
			best[k] = c
			order = append(order, k)
			continue
		}
		if mergeRank(c.Confidence) < mergeRank(cur.Confidence) {
			c.Params = unionParams(cur.Params, c.Params)
			if c.From == "" {
				c.From = cur.From
			}
			best[k] = c
		} else {
			cur.Params = unionParams(cur.Params, c.Params)
			if cur.From == "" {
				cur.From = c.From
			}
			best[k] = cur
		}
	}
	out := make([]Candidate, 0, len(order))
	for _, k := range order {
		out = append(out, best[k])
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].URL != out[j].URL {
			return out[i].URL < out[j].URL
		}
		return out[i].Method < out[j].Method
	})
	return out
}

func unionParams(a, b []Param) []Param {
	seen := map[string]bool{}
	var out []Param
	for _, p := range append(append([]Param(nil), a...), b...) {
		k := strings.ToLower(p.In) + ":" + strings.ToLower(p.Name)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
	}
	return out
}

func init() {
	Register(OpenAPIExtractor{})
	Register(GraphQLIntrospector{})
	Register(KatanaExtractor{})
	Register(JSStaticExtractor{})
	Register(HTMLFormExtractor{})
	Register(ResponseExtractor{})
}
