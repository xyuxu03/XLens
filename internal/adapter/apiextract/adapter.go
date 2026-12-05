// Package apiextract adapts the M6 extractor registry (internal/extract) to
// the capability contract. Pure Go: plain net/http fetching, no PD.
package apiextract

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/extract"
	"github.com/xyuxu/xlens/internal/netx"
)

type Config struct {
	Timeout     time.Duration
	MaxBodySize int64
}

// Defaults for the extractor HTTP client.
const (
	DefaultTimeout = 10 * time.Second
	userAgent      = "xlens-endpoint-extractor/1.0"
)

type Adapter struct {
	cfg    Config
	client *http.Client
	log    *slog.Logger
}

func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if log == nil {
		log = slog.Default()
	}
	return &Adapter{
		cfg:    cfg,
		client: newClient(cfg.Timeout, nil),
		log:    log,
	}
}

// redirectPolicy bounds redirect hops (each hop is additionally guarded by
// the job's guard proxy upstream, audit P0-2).
func redirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return http.ErrUseLastResponse
	}
	return nil
}

func newClient(timeout time.Duration, transport http.RoundTripper) *http.Client {
	c := &http.Client{Timeout: timeout, CheckRedirect: redirectPolicy}
	if transport != nil {
		c.Transport = transport
	}
	return c
}

// headerTransport injects fixed headers (auth material incl. Cookie) into
// every outgoing request — the transport-level seam so all extractors
// (openapi/graphql/js/secrets fetches) inherit authentication without each
// knowing about it.
type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	return t.base.RoundTrip(req)
}

// clientFor returns a client for the job: the shared direct client when no
// proxy and no auth material; otherwise a per-job client whose transport
// routes through the guard proxy (per-hop scope/egress enforcement, ADR
// 0008) and injects the auth headers on every request.
func (a *Adapter) clientFor(proxyURL string, headers map[string]string) (*http.Client, error) {
	if proxyURL == "" && len(headers) == 0 {
		return a.client, nil
	}
	base := http.DefaultTransport
	if proxyURL != "" {
		tr, err := netx.Transport(proxyURL)
		if err != nil {
			return nil, err
		}
		base = tr
	}
	return newClient(a.cfg.Timeout, headerTransport{base: base, headers: headers}), nil
}

func (a *Adapter) Extract(ctx context.Context, q capability.ExtractQuery, endpoints func(capability.ExtractCandidate) error, secrets func(capability.SecretResult) error, domains func(capability.DomainResult) error, documents func(capability.JSDocumentResult) error) error {
	client, err := a.clientFor(q.Proxy, q.Headers)
	if err != nil {
		return err
	}
	gates := extract.Gates{
		OpenAPI:  q.OpenAPI,
		GraphQL:  q.GraphQL,
		JS:       q.JS,
		Forms:    q.Forms,
		Response: q.Response,
	}
	req := extract.Request{
		Origins: q.Origins,
		Sites:   q.Sites,
		Records: make([]extract.Record, 0, len(q.Records)),
	}
	for _, r := range q.Records {
		forms := make([]extract.Form, 0, len(r.Forms))
		for _, form := range r.Forms {
			forms = append(forms, extract.Form{
				Method: form.Method, Action: form.Action, Enctype: form.Enctype, Parameters: form.Parameters,
			})
		}
		req.Records = append(req.Records, extract.Record{URL: r.URL, Method: r.Method, StatusCode: r.StatusCode, Forms: forms})
	}
	// Direct site discovery: fetch every live root's HTML + inline/external
	// scripts even when the crawl stage was skipped or missed the JS. This is
	// the ARL WebInfoHunter-equivalent path and makes endpoint coverage
	// independent of katana's scheduling.
	if len(req.Sites) > 0 {
		discovered := extract.DiscoverSiteRecords(ctx, client, req.Sites, extract.DefaultMaxScriptsPerSite)
		req.Records = mergeExtractRecords(req.Records, discovered)
	}
	req.Documents = extract.FetchJSDocuments(ctx, client, req, a.cfg.MaxBodySize)
	if documents != nil {
		for _, doc := range req.Documents {
			if err := documents(capability.JSDocumentResult{
				URL: doc.URL, ContentType: doc.ContentType, StatusCode: doc.StatusCode,
				BodyHash: doc.BodyHash, Size: doc.Size, Body: doc.Body,
				Diagnostics: doc.Parse.Diagnostics, StaticCalls: doc.Parse.StaticCalls,
				DynamicCalls: doc.Parse.DynamicCalls, Candidates: doc.Parse.Candidates,
			}); err != nil {
				return err
			}
		}
	}
	for _, c := range extract.Run(ctx, client, req, gates) {
		if err := endpoints(toCandidate(c)); err != nil {
			return err
		}
	}
	if q.Secrets {
		for _, s := range extract.RunSecrets(ctx, client, req) {
			if err := secrets(capability.SecretResult{Kind: s.Kind, Value: s.Value, From: s.From, Context: s.Context, Confidence: s.Confidence, Risk: s.Risk}); err != nil {
				return err
			}
		}
	}
	// JS subdomain harvesting (P2-1, ARL WebInfoHunter equivalent): always
	// mine domains from JS bodies — newly discovered subdomains feed back
	// into the resolve stage via a feedback edge, growing the asset graph.
	for _, d := range extract.RunDomains(ctx, client, req) {
		if err := domains(capability.DomainResult{Host: d.Host, From: d.From}); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// mergeExtractRecords dedupes discovered page/JS records against crawl
// records. If a page already exists, its inline scripts are attached to the
// existing record so form/response extractors keep the crawl metadata.
func mergeExtractRecords(base, extra []extract.Record) []extract.Record {
	index := make(map[string]int, len(base))
	for i, r := range base {
		if r.URL != "" {
			index[r.URL] = i
		}
	}
	for _, r := range extra {
		if r.URL == "" {
			continue
		}
		if i, ok := index[r.URL]; ok {
			if len(r.InlineJS) > 0 {
				base[i].InlineJS = append(base[i].InlineJS, r.InlineJS...)
			}
			if base[i].StatusCode == 0 {
				base[i].StatusCode = r.StatusCode
			}
			continue
		}
		index[r.URL] = len(base)
		base = append(base, r)
	}
	return base
}

func toCandidate(c extract.Candidate) capability.ExtractCandidate {
	out := capability.ExtractCandidate{
		Method:      c.Method,
		URL:         c.URL,
		ContentType: c.ContentType,
		StatusCode:  c.StatusCode,
		Source:      c.Source,
		Confidence:  c.Confidence,
		From:        c.From,
	}
	for _, p := range c.Params {
		out.Params = append(out.Params, capability.ExtractParam{Name: p.Name, In: p.In, Type: p.Type})
	}
	return out
}
