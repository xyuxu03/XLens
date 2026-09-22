package extract

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// ResponseExtractor probes crawl-record URLs that answered JSON (or whose
// path looks like an API) and records them as weak candidates: a JSON
// endpoint is evidence of *something*, but only a spec is authoritative
// (architecture §9 honest boundary).
type ResponseExtractor struct{}

func (ResponseExtractor) Name() string { return SourceResponse }

func (e ResponseExtractor) Extract(ctx context.Context, client *http.Client, req Request, emit func(Candidate) error) error {
	seen := map[string]bool{}
	for _, r := range req.Records {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if r.URL == "" || seen[r.URL] || isStaticAsset(r.URL) {
			continue
		}
		seen[r.URL] = true
		body, ctype, ok := fetch(ctx, client, r.URL)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(string(body))
		isJSON := strings.Contains(ctype, "json") ||
			strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")
		if !isJSON {
			continue
		}
		cand := Candidate{
			Method:      http.MethodGet,
			URL:         r.URL,
			ContentType: "application/json",
			Source:      SourceResponse,
			Confidence:  ConfidenceWeak,
			From:        r.URL,
		}
		// Object keys at the top level hint at the response shape.
		var probe map[string]any
		if json.Unmarshal(body, &probe) == nil {
			var params []Param
			for k := range probe {
				params = append(params, Param{Name: k, In: "response", Type: "field"})
			}
			if len(params) > 0 && len(params) < 32 {
				cand.Params = params
			}
		}
		if err := emit(cand); err != nil {
			return err
		}
	}
	return ctx.Err()
}
