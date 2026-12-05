package extract

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// KatanaExtractor mines the crawl records themselves: every crawled HTTP
// endpoint (page, form-ish URL, API-looking path) becomes a candidate.
type KatanaExtractor struct{}

func (KatanaExtractor) Name() string { return SourceKatana }

func (e KatanaExtractor) Extract(ctx context.Context, client *http.Client, req Request, emit func(Candidate) error) error {
	for _, r := range req.Records {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if r.URL == "" || isStaticAsset(r.URL) {
			continue
		}
		method := strings.ToUpper(r.Method)
		if method == "" {
			method = http.MethodGet
		}
		if err := emit(Candidate{
			Method:     method,
			URL:        r.URL,
			Params:     queryParams(r.URL),
			StatusCode: r.StatusCode,
			Source:     SourceKatana,
			Confidence: ConfidenceCandidate,
			From:       r.URL,
		}); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// JSStaticExtractor fetches JavaScript assets discovered by the crawl and
// mines fetch/axios/XHR/API-path literals from their source.
type JSStaticExtractor struct{}

func (JSStaticExtractor) Name() string { return SourceJS }

func (e JSStaticExtractor) Extract(ctx context.Context, client *http.Client, req Request, emit func(Candidate) error) error {
	seen := map[string]bool{}
	docs := documentIndex(documentsForRequest(ctx, client, req))
	for _, r := range req.Records {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if r.URL == "" {
			continue
		}
		if !seen["inline:"+r.URL] {
			seen["inline:"+r.URL] = true
			for _, src := range r.InlineJS {
				for _, cand := range mineJS(src, r.URL) {
					cand.From = r.URL
					if err := emit(cand); err != nil {
						return err
					}
				}
			}
		}
		if !isJSAsset(r.URL) || seen[r.URL] {
			continue
		}
		seen[r.URL] = true
		doc, ok := docs[r.URL]
		if !ok {
			continue
		}
		candidates, _ := documentCandidates(doc)
		for _, cand := range candidates {
			if err := emit(cand); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

type jsDocumentIndex map[string]JSDocument

func documentIndex(docs []JSDocument) jsDocumentIndex {
	out := make(jsDocumentIndex, len(docs))
	for _, doc := range docs {
		if doc.URL != "" {
			out[doc.URL] = doc
		}
	}
	return out
}

func queryParams(rawURL string) []Param {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	query := parsed.Query()
	names := make([]string, 0, len(query))
	for name := range query {
		if name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	params := make([]Param, 0, len(names))
	for _, name := range names {
		params = append(params, Param{Name: name, In: "query"})
	}
	return params
}

func isStaticAsset(u string) bool {
	p := strings.ToLower(u)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	for _, ext := range []string{
		".js", ".mjs", ".css", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".ico",
		".woff", ".woff2", ".ttf", ".eot", ".map", ".txt", ".xml", ".pdf",
		".zip", ".gz", ".mp4", ".webm", ".webp", ".avif",
	} {
		if strings.HasSuffix(p, ext) {
			return true
		}
	}
	return false
}

func isJSAsset(u string) bool {
	p := strings.ToLower(u)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	return strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".mjs")
}
