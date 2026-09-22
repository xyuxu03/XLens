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
		cfg: cfg,
		client: &http.Client{
			Timeout: cfg.Timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		},
		log: log,
	}
}

func (a *Adapter) Extract(ctx context.Context, q capability.ExtractQuery, endpoints func(capability.ExtractCandidate) error, secrets func(capability.SecretResult) error) error {
	gates := extract.Gates{
		OpenAPI:  q.OpenAPI,
		GraphQL:  q.GraphQL,
		JS:       q.JS,
		Forms:    q.Forms,
		Response: q.Response,
	}
	req := extract.Request{
		Origins: q.Origins,
		Records: make([]extract.Record, 0, len(q.Records)),
	}
	for _, r := range q.Records {
		req.Records = append(req.Records, extract.Record{URL: r.URL, Method: r.Method, StatusCode: r.StatusCode})
	}
	for _, c := range extract.Run(ctx, a.client, req, gates) {
		if err := endpoints(toCandidate(c)); err != nil {
			return err
		}
	}
	if q.Secrets {
		for _, s := range extract.RunSecrets(ctx, a.client, req) {
			if err := secrets(capability.SecretResult{Kind: s.Kind, Value: s.Value, From: s.From, Context: s.Context}); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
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
