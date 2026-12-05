package extract

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"strings"
)

const defaultMaxJSDocumentBytes int64 = 4 << 20

// JSParseMetadata describes deterministic parser coverage. DynamicCalls is a
// count of request-looking calls whose URL or method could not be resolved;
// no endpoint is invented for them. Diagnostics is bounded and never contains
// source bodies or expression values.
type JSParseMetadata struct {
	StaticCalls  int      `json:"static_calls,omitempty"`
	DynamicCalls int      `json:"dynamic_calls,omitempty"`
	Candidates   int      `json:"candidates,omitempty"`
	Diagnostics  []string `json:"diagnostics,omitempty"`
}

// JSDocument is the raw, content-addressed JavaScript input shared by all JS
// miners. BodyHash is the lowercase SHA-256 of Body.
type JSDocument struct {
	URL         string `json:"url"`
	ContentType string `json:"content_type,omitempty"`
	StatusCode  int    `json:"status_code,omitempty"`
	BodyHash    string `json:"body_hash"`
	Size        int    `json:"size"`
	Body        []byte `json:"-"`
	Parse       JSParseMetadata

	candidates []Candidate
	parsed     bool
}

// FetchJSDocuments fetches each external script once. The optional limit is
// used by the adapter's MaxBodySize config; oversized responses are skipped so
// a hash can never describe a truncated body. HTML error pages are rejected
// even when their URL ends in .js or their Content-Type claims JavaScript.
func FetchJSDocuments(ctx context.Context, client *http.Client, req Request, maxBytes ...int64) []JSDocument {
	limit := defaultMaxJSDocumentBytes
	if len(maxBytes) > 0 && maxBytes[0] > 0 {
		limit = maxBytes[0]
	}
	seen := make(map[string]bool)
	out := make([]JSDocument, 0)
	for _, r := range req.Records {
		if ctx.Err() != nil {
			break
		}
		if r.URL == "" || seen[r.URL] || !isJSAsset(r.URL) {
			continue
		}
		seen[r.URL] = true
		body, contentType, status, ok := fetchDocumentResponse(ctx, client, r.URL, limit)
		if !ok || len(body) == 0 || !isJavaScriptResponse(r.URL, contentType, body) {
			continue
		}
		sum := sha256.Sum256(body)
		doc := JSDocument{
			URL: r.URL, ContentType: strings.TrimSpace(contentType), StatusCode: status,
			BodyHash: hex.EncodeToString(sum[:]), Size: len(body), Body: body,
		}
		doc.candidates, doc.Parse = mineJSDetailed(string(body), r.URL)
		for i := range doc.candidates {
			doc.candidates[i].From = r.URL
		}
		doc.Parse.Candidates = len(doc.candidates)
		doc.parsed = true
		out = append(out, doc)
	}
	return out
}

// documentsForRequest preserves the standalone extractor API while allowing
// the adapter to provide one shared fetch result to every miner.
func documentsForRequest(ctx context.Context, client *http.Client, req Request) []JSDocument {
	if req.Documents != nil {
		return req.Documents
	}
	return FetchJSDocuments(ctx, client, req)
}

func documentCandidates(doc JSDocument) ([]Candidate, JSParseMetadata) {
	if doc.parsed {
		return doc.candidates, doc.Parse
	}
	candidates, metadata := mineJSDetailed(string(doc.Body), doc.URL)
	for i := range candidates {
		candidates[i].From = doc.URL
	}
	metadata.Candidates = len(candidates)
	return candidates, metadata
}

func isJavaScriptResponse(rawURL, contentType string, body []byte) bool {
	mediaType := javascriptMediaType(contentType)
	if mediaType == "text/html" || mediaType == "application/xhtml+xml" || looksLikeHTML(body) {
		return false
	}
	if isJavaScriptMIME(mediaType) {
		return true
	}
	// A script path may be served as text/plain (or without a useful MIME).
	// Other explicit formats are not JavaScript.
	if !isJSAsset(rawURL) {
		return false
	}
	switch mediaType {
	case "", "text/plain", "application/octet-stream", "binary/octet-stream":
		return true
	default:
		return false
	}
}

func javascriptMediaType(contentType string) string {
	contentType = strings.TrimSpace(contentType)
	if contentType == "" {
		return ""
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType, _, _ = strings.Cut(contentType, ";")
	}
	return strings.ToLower(strings.TrimSpace(mediaType))
}

func isJavaScriptMIME(mediaType string) bool {
	switch mediaType {
	case "application/javascript", "application/x-javascript", "application/ecmascript",
		"text/javascript", "text/ecmascript", "text/jscript", "text/livescript":
		return true
	}
	return strings.HasSuffix(mediaType, "+javascript") || strings.HasSuffix(mediaType, "+ecmascript")
}

func looksLikeHTML(body []byte) bool {
	const prefixBytes = 1024
	prefix := body
	if len(prefix) > prefixBytes {
		prefix = prefix[:prefixBytes]
	}
	prefix = bytes.TrimSpace(bytes.TrimPrefix(prefix, []byte{0xEF, 0xBB, 0xBF}))
	lower := strings.ToLower(string(prefix))
	for _, start := range []string{
		"<!doctype html", "<html", "<head", "<body", "<script", "<title",
		"<meta", "<div", "<main", "<form", "<!--",
	} {
		if strings.HasPrefix(lower, start) {
			return true
		}
	}
	return false
}

// fetchDocumentResponse reads one complete response up to maxBytes. Oversized
// bodies are rejected rather than silently truncated: document hashes must
// always identify the actual response bytes.
func fetchDocumentResponse(ctx context.Context, client *http.Client, u string, maxBytes int64) ([]byte, string, int, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", 0, false
	}
	req.Header.Set("User-Agent", "xlens-endpoint-extractor")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", 0, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, "", resp.StatusCode, false
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxJSDocumentBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || int64(len(body)) > maxBytes {
		return nil, "", resp.StatusCode, false
	}
	return body, resp.Header.Get("Content-Type"), resp.StatusCode, true
}
