package extract

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// OpenAPIExtractor probes well-known spec locations on every webapp origin
// (/openapi.json, /swagger.json, /swagger/v1/swagger.json, /api-docs, /docs,
// /redoc) and parses OpenAPI 3 / Swagger 2 documents into authoritative
// endpoints (method + params from path/query parameters).
type OpenAPIExtractor struct{}

func (OpenAPIExtractor) Name() string { return SourceOpenAPI }

var openAPIPaths = []string{
	"/openapi.json",
	"/swagger.json",
	"/swagger/v1/swagger.json",
	"/api/openapi.json",
	"/api/swagger.json",
	"/v3/api-docs",
}

// specInHTML finds the swagger/openapi spec URL inside a docs page.
var specInHTML = regexp.MustCompile(`(?i)(?:url|spec-url|specUrl)\s*[:=]\s*["']([^"']*(?:openapi|swagger)[^"']*)["']`)

func (e OpenAPIExtractor) Extract(ctx context.Context, client *http.Client, req Request, emit func(Candidate) error) error {
	for _, origin := range req.Origins {
		for _, path := range openAPIPaths {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			specURL := strings.TrimRight(origin, "/") + path
			doc, ok, err := fetchJSON(ctx, client, specURL)
			if err != nil || !ok {
				continue
			}
			if n := emitSpec(ctx, doc, specURL, emit); n > 0 {
				break // one spec per origin is enough
			}
		}
		// Docs pages that embed a spec reference.
		for _, path := range []string{"/docs", "/redoc", "/api-docs", "/swagger"} {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			pageURL := strings.TrimRight(origin, "/") + path
			body, ctype, ok := fetch(ctx, client, pageURL)
			if !ok || !strings.Contains(ctype, "html") {
				continue
			}
			for _, m := range specInHTML.FindAllStringSubmatch(string(body), -1) {
				specURL := resolveURL(pageURL, m[1])
				if specURL == "" {
					continue
				}
				doc, ok, err := fetchJSON(ctx, client, specURL)
				if err != nil || !ok {
					continue
				}
				if emitSpec(ctx, doc, specURL, emit) > 0 {
					break
				}
			}
		}
	}
	return ctx.Err()
}

// emitSpec parses an OpenAPI/Swagger document and emits one candidate per
// (path, method). Returns the number of candidates emitted.
func emitSpec(ctx context.Context, doc map[string]any, specURL string, emit func(Candidate) error) int {
	paths, _ := doc["paths"].(map[string]any)
	if len(paths) == 0 {
		return 0
	}
	n := 0
	base := ""
	if servers, ok := doc["servers"].([]any); ok && len(servers) > 0 {
		if s, ok := servers[0].(map[string]any); ok {
			if u, ok := s["url"].(string); ok && strings.Contains(u, "://") {
				base = strings.TrimRight(u, "/")
			}
		}
	}
	for path, item := range paths {
		operations, _ := item.(map[string]any)
		for method, op := range operations {
			m := strings.ToUpper(method)
			if !isHTTPMethod(m) {
				continue
			}
			fullURL := joinSpecURL(base, specURL, path)
			if fullURL == "" {
				continue
			}
			cand := Candidate{
				Method:      m,
				URL:         fullURL,
				Source:      SourceOpenAPI,
				Confidence:  ConfidenceAuthoritative,
				ContentType: "application/json",
				From:        specURL,
			}
			if opMap, ok := op.(map[string]any); ok {
				cand.Params = specParams(opMap)
				if summ, ok := opMap["summary"].(string); ok && summ != "" {
					_ = summ // summaries are not part of the endpoint model
				}
			}
			_ = emit(cand)
			n++
		}
	}
	return n
}

func specParams(op map[string]any) []Param {
	var out []Param
	if params, ok := op["parameters"].([]any); ok {
		for _, raw := range params {
			p, _ := raw.(map[string]any)
			name, _ := p["name"].(string)
			in, _ := p["in"].(string)
			typ := ""
			if schema, ok := p["schema"].(map[string]any); ok {
				typ, _ = schema["type"].(string)
			}
			if t, ok := p["type"].(string); ok && typ == "" {
				typ = t
			}
			if name != "" {
				out = append(out, Param{Name: name, In: in, Type: typ})
			}
		}
	}
	if rb, ok := op["requestBody"].(map[string]any); ok {
		if content, ok := rb["content"].(map[string]any); ok {
			for ctype, media := range content {
				if m, ok := media.(map[string]any); ok {
					if schema, ok := m["schema"].(map[string]any); ok {
						if props, ok := schema["properties"].(map[string]any); ok {
							for name := range props {
								out = append(out, Param{Name: name, In: "body", Type: strings.TrimPrefix(ctype, "application/")})
							}
						}
					}
				}
			}
		}
	}
	return out
}

func isHTTPMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete,
		http.MethodPatch, http.MethodOptions, http.MethodHead, "TRACE":
		return true
	}
	return false
}

// joinSpecURL builds the absolute endpoint URL: server base if present,
// otherwise the spec's own origin.
func joinSpecURL(base, specURL, path string) string {
	if strings.HasPrefix(path, "://") || strings.Contains(path, "://") {
		return path
	}
	root := base
	if root == "" {
		if u, err := url.Parse(specURL); err == nil {
			scheme := u.Scheme
			if scheme == "" {
				scheme = "http"
			}
			root = scheme + "://" + u.Host
		} else {
			return ""
		}
	}
	return strings.TrimRight(root, "/") + path
}

func resolveURL(base, ref string) string {
	if strings.Contains(ref, "://") {
		return ref
	}
	b, err := url.Parse(base)
	if err != nil {
		return ""
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	return b.ResolveReference(r).String()
}

func fetch(ctx context.Context, client *http.Client, u string) ([]byte, string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", false
	}
	req.Header.Set("User-Agent", "xlens-endpoint-extractor")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, "", false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, "", false
	}
	return body, resp.Header.Get("Content-Type"), true
}

func fetchJSON(ctx context.Context, client *http.Client, u string) (map[string]any, bool, error) {
	body, ctype, ok := fetch(ctx, client, u)
	if !ok {
		return nil, false, nil
	}
	if !strings.Contains(ctype, "json") && !strings.HasPrefix(strings.TrimSpace(string(body)), "{") {
		return nil, false, nil
	}
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, false, nil
	}
	if _, hasPaths := doc["paths"]; !hasPaths {
		return nil, false, nil
	}
	return doc, true, nil
}
