// Package pagefetch is the shared, pure-Go page/body fetch adapter.
//
// It performs exactly one caller-supplied HTTP request and returns the raw
// response metadata/body. It deliberately owns no dialer, no default client,
// no redirect policy and no egress/scope guard: the executor must provide a
// guarded *http.Client and request context. Fetch does not hash, diff, triage
// or persist anything; those belong to the page-watch/sensitive services.
package pagefetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

const (
	// DefaultMaxBodyBytes matches the shared page/sensitive fetch budget.
	DefaultMaxBodyBytes int64 = 8 << 20
)

var (
	ErrNilClient           = errors.New("pagefetch: http client is required")
	ErrInvalidMaxBodyBytes = errors.New("pagefetch: max body bytes must be > 0")
	ErrInvalidURL          = errors.New("pagefetch: invalid URL")
	ErrBodyTooLarge        = errors.New("pagefetch: body exceeds max body bytes")
	ErrUnsupportedContent  = errors.New("pagefetch: unsupported content type")
	ErrInvalidEncoding     = errors.New("pagefetch: invalid or unsupported text encoding")
	ErrPDFNotText          = errors.New("pagefetch: PDF body is not text")
)

// Config holds fetcher-wide defaults. Client must be non-nil and is owned by
// the caller (timeouts, proxy, redirect/egress guards and TLS policy all live
// there). MaxBodyBytes <= 0 uses DefaultMaxBodyBytes.
type Config struct {
	Client       *http.Client
	MaxBodyBytes int64
	AcceptPDF    bool
	AcceptBinary bool
	UserAgent    string
}

// Request is one fetch. MaxBodyBytes <= 0 inherits Config.MaxBodyBytes.
// AcceptPDF/AcceptBinary are OR-ed with the Config defaults.
type Request struct {
	URL          string
	Headers      http.Header
	MaxBodyBytes int64
	AcceptPDF    bool
	AcceptBinary bool
}

// Response is the raw fetched body plus provenance. Body is never silently
// truncated: exceeding the limit returns ErrBodyTooLarge.
type Response struct {
	URL         string
	FinalURL    string
	StatusCode  int
	ContentType string
	Header      http.Header
	Body        []byte
	FetchedAt   time.Time
	Truncated   bool
}

// Fetcher performs caller-guarded GET requests.
type Fetcher struct {
	client       *http.Client
	maxBodyBytes int64
	acceptPDF    bool
	acceptBinary bool
	userAgent    string
}

func New(cfg Config) (*Fetcher, error) {
	if cfg.Client == nil {
		return nil, ErrNilClient
	}
	maxBody := cfg.MaxBodyBytes
	if maxBody == 0 {
		maxBody = DefaultMaxBodyBytes
	}
	if maxBody < 0 {
		return nil, ErrInvalidMaxBodyBytes
	}
	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = "XLens-pagefetch/1.0"
	}
	return &Fetcher{
		client: cfg.Client, maxBodyBytes: maxBody,
		acceptPDF: cfg.AcceptPDF, acceptBinary: cfg.AcceptBinary, userAgent: ua,
	}, nil
}

func (f *Fetcher) Fetch(ctx context.Context, req Request) (*Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rawURL := strings.TrimSpace(req.URL)
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("%w: %q", ErrInvalidURL, rawURL)
	}
	maxBody := req.MaxBodyBytes
	if maxBody == 0 {
		maxBody = f.maxBodyBytes
	}
	if maxBody < 0 {
		return nil, ErrInvalidMaxBodyBytes
	}
	acceptPDF := f.acceptPDF || req.AcceptPDF
	acceptBinary := f.acceptBinary || req.AcceptBinary

	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}
	if req.Headers != nil {
		hreq.Header = req.Headers.Clone()
	}
	if hreq.Header.Get("User-Agent") == "" {
		hreq.Header.Set("User-Agent", f.userAgent)
	}

	resp, err := f.client.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("pagefetch: request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := readLimited(ctx, resp.Body, maxBody)
	if err != nil {
		return nil, err
	}
	mediaType, contentType := normalizeContentType(resp.Header.Get("Content-Type"), body)
	if err := validateContentType(mediaType, acceptPDF, acceptBinary); err != nil {
		return nil, err
	}
	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return &Response{
		URL: rawURL, FinalURL: finalURL, StatusCode: resp.StatusCode,
		ContentType: contentType, Header: resp.Header.Clone(), Body: body,
		FetchedAt: time.Now().UTC(), Truncated: false,
	}, nil
}

func readLimited(ctx context.Context, r io.Reader, maxBody int64) ([]byte, error) {
	if maxBody < 0 {
		return nil, ErrInvalidMaxBodyBytes
	}
	limited := io.LimitReader(contextReader{ctx: ctx, r: r}, maxBody+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("pagefetch: read body: %w", err)
	}
	if int64(len(body)) > maxBody {
		return nil, fmt.Errorf("%w: read more than %d bytes", ErrBodyTooLarge, maxBody)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return body, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	default:
		return r.r.Read(p)
	}
}

func normalizeContentType(header string, body []byte) (mediaType, contentType string) {
	if bytes.HasPrefix(body, []byte("%PDF-")) {
		return "application/pdf", "application/pdf"
	}
	declared := strings.TrimSpace(header)
	mt, _, err := mime.ParseMediaType(declared)
	if err != nil {
		mt = ""
	}
	mt = strings.ToLower(strings.TrimSpace(mt))
	if mt == "" || mt == "application/octet-stream" {
		sniffed := http.DetectContentType(body)
		if smt, _, err := mime.ParseMediaType(sniffed); err == nil && smt != "" {
			return strings.ToLower(smt), sniffed
		}
		return "application/octet-stream", "application/octet-stream"
	}
	return mt, declared
}

func validateContentType(mediaType string, acceptPDF, acceptBinary bool) error {
	switch {
	case mediaType == "application/pdf":
		if !acceptPDF {
			return fmt.Errorf("%w: %s (PDF disabled)", ErrUnsupportedContent, mediaType)
		}
		return nil
	case isTextMediaType(mediaType):
		return nil
	case strings.HasPrefix(mediaType, "image/"),
		strings.HasPrefix(mediaType, "audio/"),
		strings.HasPrefix(mediaType, "video/"),
		strings.HasPrefix(mediaType, "font/"):
		return fmt.Errorf("%w: %s", ErrUnsupportedContent, mediaType)
	default:
		if !acceptBinary {
			return fmt.Errorf("%w: %s (binary disabled)", ErrUnsupportedContent, mediaType)
		}
		return nil
	}
}

func isTextMediaType(mediaType string) bool {
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	switch mediaType {
	case "application/json", "application/ld+json", "application/x-ndjson",
		"application/javascript", "application/x-javascript",
		"application/xml", "application/xhtml+xml",
		"application/rss+xml", "application/atom+xml",
		"application/x-www-form-urlencoded", "application/graphql":
		return true
	}
	return strings.HasSuffix(mediaType, "+json") || strings.HasSuffix(mediaType, "+xml")
}

// Text decodes the response body as UTF-8 text, converting a declared/common
// HTML charset when needed. PDFs and binary/media bodies are rejected; the raw
// PDF body remains available in Response.Body for the sensitive engine.
func (r *Response) Text() (string, error) {
	if r == nil {
		return "", ErrUnsupportedContent
	}
	return DecodeText(r.Body, r.ContentType)
}

// DecodeText validates UTF-8 and converts common declared charsets. Invalid or
// unsupported encodings fail explicitly instead of being silently mangled.
func DecodeText(body []byte, contentType string) (string, error) {
	mt, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		mt = ""
	}
	mt = strings.ToLower(strings.TrimSpace(mt))
	if mt == "application/pdf" || bytes.HasPrefix(body, []byte("%PDF-")) {
		return "", ErrPDFNotText
	}
	if mt != "" && !isTextMediaType(mt) {
		return "", fmt.Errorf("%w: %s", ErrUnsupportedContent, mt)
	}
	if utf8.Valid(body) {
		return string(body), nil
	}
	if cs := strings.TrimSpace(params["charset"]); cs != "" {
		reader, err := charset.NewReaderLabel(cs, bytes.NewReader(body))
		if err != nil {
			return "", fmt.Errorf("%w: charset %q: %v", ErrInvalidEncoding, cs, err)
		}
		return readDecoded(reader)
	}
	if strings.HasPrefix(mt, "text/html") || strings.HasPrefix(mt, "application/xhtml+xml") {
		reader, err := charset.NewReader(bytes.NewReader(body), contentType)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrInvalidEncoding, err)
		}
		return readDecoded(reader)
	}
	return "", ErrInvalidEncoding
}

func readDecoded(r io.Reader) (string, error) {
	out, err := io.ReadAll(r)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidEncoding, err)
	}
	if !utf8.Valid(out) {
		return "", ErrInvalidEncoding
	}
	return string(out), nil
}
