package pagefetch

import (
	"context"
	"net/http"

	"github.com/xyuxu/xlens/internal/capability"
)

// CapabilityFactory binds page-fetchers to job-scoped guarded clients. The
// factory itself is stateless and wired once at boot; every NewFetcher call
// receives the executor's per-job *http.Client (guarded transport, redirect
// checks, upstream proxy) so the adapter never dials on its own.
type CapabilityFactory struct{}

func NewCapabilityFactory() *CapabilityFactory { return &CapabilityFactory{} }

func (CapabilityFactory) NewFetcher(client *http.Client, maxBodyBytes int64, acceptPDF bool) (capability.SensitiveFetcher, error) {
	f, err := New(Config{
		Client:       client,
		MaxBodyBytes: maxBodyBytes,
		AcceptPDF:    acceptPDF,
		// Plain HTML/JS/text only: binary blobs are rejected here and the
		// engine skips them anyway. PDFs are handled through AcceptPDF.
		AcceptBinary: false,
	})
	if err != nil {
		return nil, err
	}
	return capabilityFetcher{f: f}, nil
}

type capabilityFetcher struct{ f *Fetcher }

func (s capabilityFetcher) Fetch(ctx context.Context, req capability.SensitiveFetchRequest) (capability.SensitiveFetchResponse, error) {
	var headers http.Header
	if len(req.Headers) > 0 {
		headers = make(http.Header, len(req.Headers))
		for k, v := range req.Headers {
			headers.Set(k, v)
		}
	}
	res, err := s.f.Fetch(ctx, Request{
		URL:          req.URL,
		Headers:      headers,
		MaxBodyBytes: req.MaxBodyBytes,
		AcceptPDF:    req.AcceptPDF,
	})
	if err != nil {
		return capability.SensitiveFetchResponse{}, err
	}
	return capability.SensitiveFetchResponse{
		URL:         res.URL,
		FinalURL:    res.FinalURL,
		StatusCode:  res.StatusCode,
		ContentType: res.ContentType,
		Body:        res.Body,
		Truncated:   res.Truncated,
	}, nil
}
