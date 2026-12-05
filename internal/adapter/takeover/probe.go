package takeover

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
)

// probe is one fetched HTTP response, kept small and match-ready.
type probe struct {
	url         string // requested URL
	finalURL    string // URL after redirects
	status      int
	contentType string
	header      http.Header
	body        []byte
	truncated   bool
	err         error
}

// errBodyTooLarge signals that the response body exceeded MaxBodyBytes; the
// truncated prefix is still usable for evidence matching.
var errBodyTooLarge = errors.New("response body exceeds limit")

// fetch performs one GET against rawURL through the injected client.
func (d *Detector) fetch(ctx context.Context, rawURL string) *probe {
	p := &probe{url: rawURL}

	reqCtx := ctx
	cancel := func() {}
	if d.cfg.RequestTimeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, d.cfg.RequestTimeout)
	}
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		p.err = err
		return p
	}
	for k, v := range d.cfg.Headers {
		if k == "" {
			continue
		}
		req.Header.Set(k, v)
	}

	// Clone the injected client per request so per-request timeout and
	// redirect policy can be layered on without mutating the caller's
	// client (Transport is shared and safe for concurrent use).
	client := *d.cfg.Client
	if d.cfg.CheckRedirect != nil {
		client.CheckRedirect = d.cfg.CheckRedirect
	}
	if d.cfg.RequestTimeout > 0 {
		client.Timeout = d.cfg.RequestTimeout
	}

	resp, err := client.Do(req)
	if err != nil {
		p.err = err
		return p
	}
	defer resp.Body.Close()

	p.status = resp.StatusCode
	p.contentType = resp.Header.Get("Content-Type")
	p.header = resp.Header
	if resp.Request != nil && resp.Request.URL != nil {
		p.finalURL = resp.Request.URL.String()
	}

	body, rerr := readLimited(resp.Body, d.cfg.MaxBodyBytes)
	p.body = body
	switch {
	case errors.Is(rerr, errBodyTooLarge):
		p.truncated = true
	case rerr != nil:
		p.err = rerr
	}
	return p
}

// readLimited reads at most max bytes; reading more than max yields
// errBodyTooLarge together with the first max bytes.
func readLimited(r io.Reader, max int64) ([]byte, error) {
	if max <= 0 {
		max = 1
	}
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return data, err
	}
	if int64(len(data)) > max {
		return data[:max], errBodyTooLarge
	}
	return data, nil
}

func lowerBytes(b []byte) []byte {
	return bytes.ToLower(b)
}

func containsBytes(hay, needle []byte) bool {
	return bytes.Contains(hay, needle)
}
