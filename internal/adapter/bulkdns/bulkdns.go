// Package bulkdns provides a pure-Go bulk resolve accelerator used for large
// bruteforce batches. It replaces the old external massdns binary: the same
// hit-set contract (name → A/AAAA answers), no process to install, no temp
// files. shuffledns was evaluated for this role but is itself a wrapper
// around the massdns binary, so it would not have removed the dependency.
package bulkdns

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/projectdiscovery/retryabledns"
)

var defaultDoHEndpoints = []string{
	"https://dns.google/resolve",
	"https://cloudflare-dns.com/dns-query",
}

// Accelerator resolves large name batches with a worker pool. The default
// large-batch path uses free public DNS-over-HTTPS endpoints with an OS
// resolver fallback; explicitly configured resolvers continue through
// retryabledns. Hits are enriched individually by the native dnsx adapter
// afterwards (CNAME/CDN/wildcard gates stay there).
type Accelerator struct {
	log         *slog.Logger
	concurrency int
	maxRetries  int
	// sem is shared by every BulkResolve call on this accelerator. Without
	// it, eight resolve jobs each running 64 workers produce 512 concurrent
	// DNS queries, causing packet loss and retry storms on a host resolver.
	sem chan struct{}
	// system uses net.DefaultResolver, which follows the OS resolver and its
	// caching behavior. Explicit custom resolvers are never replaced.
	system bool
	// doh uses persistent HTTP/2 connections instead of high-volume UDP/53,
	// which is blocked or rate-limited in many server/VPN environments.
	doh          bool
	dohEndpoints []string
	dohClient    *http.Client
	dohNext      atomic.Uint64
}

// New builds the accelerator; concurrency defaults to 64 workers.
func New(log *slog.Logger, concurrency int) *Accelerator {
	if log == nil {
		log = slog.Default()
	}
	if concurrency <= 0 {
		concurrency = 64
	}
	return &Accelerator{log: log, concurrency: concurrency, maxRetries: 2, sem: make(chan struct{}, concurrency)}
}

// WithSystemResolver selects the operating system resolver. It is useful in
// VPN/server environments where public DNS is unavailable. The default DoH
// path also falls back to this resolver when every HTTPS endpoint fails.
func (a *Accelerator) WithSystemResolver() *Accelerator {
	a.system = true
	return a
}

// WithDNSOverHTTPS selects free public DoH endpoints for large batches and
// keeps the OS resolver as a failure fallback. Optional endpoints exist for
// deterministic tests and privately operated DoH services.
func (a *Accelerator) WithDNSOverHTTPS(endpoints ...string) *Accelerator {
	if len(endpoints) == 0 {
		endpoints = defaultDoHEndpoints
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 128
	transport.MaxIdleConnsPerHost = 64
	transport.ForceAttemptHTTP2 = true
	a.doh = true
	a.system = true // HTTPS failure fallback, never the first choice.
	a.dohEndpoints = append([]string(nil), endpoints...)
	a.dohClient = &http.Client{Timeout: 5 * time.Second, Transport: transport}
	return a
}

// BulkResolve resolves names (A + AAAA) and returns only the hits. Empty
// resolver list falls back to retryabledns's bundled public resolvers when an
// explicit resolver strategy has not been selected.
func (a *Accelerator) BulkResolve(ctx context.Context, names, resolvers []string) (map[string][]string, error) {
	hits := make(map[string][]string)
	if len(names) == 0 {
		return hits, nil
	}
	var query func(context.Context, string) ([]string, error)
	switch {
	case a.doh:
		query = a.queryDoH
	case a.system:
		query = a.querySystem
	default:
		client, err := retryabledns.New(resolvers, a.maxRetries)
		if err != nil {
			return nil, err
		}
		query = func(_ context.Context, name string) ([]string, error) {
			data, err := client.QueryMultiple(name, []uint16{dns.TypeA, dns.TypeAAAA})
			if err != nil || data == nil {
				return nil, err
			}
			return append(append([]string{}, data.A...), data.AAAA...), nil
		}
	}

	jobs := make(chan string)
	var wg sync.WaitGroup
	var mu sync.Mutex
	workers := a.concurrency
	if workers > len(names) {
		workers = len(names)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for name := range jobs {
				if ctx.Err() != nil {
					return
				}
				select {
				case a.sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				ips, err := query(ctx, name)
				<-a.sem
				if err != nil || len(ips) == 0 {
					continue
				}
				mu.Lock()
				hits[name] = ips
				mu.Unlock()
			}
		}()
	}
	for _, name := range names {
		select {
		case jobs <- name:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return hits, ctx.Err()
		}
	}
	close(jobs)
	wg.Wait()
	return hits, nil
}

func (a *Accelerator) querySystem(ctx context.Context, name string) ([]string, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	records, err := net.DefaultResolver.LookupIPAddr(queryCtx, name)
	if err != nil {
		return nil, err
	}
	ips := make([]string, 0, len(records))
	for _, record := range records {
		ips = append(ips, record.IP.String())
	}
	return ips, nil
}

type dohResponse struct {
	Status int `json:"Status"`
	Answer []struct {
		Type int    `json:"type"`
		Data string `json:"data"`
	} `json:"Answer"`
}

func (a *Accelerator) queryDoH(ctx context.Context, name string) ([]string, error) {
	ips := make([]string, 0, 2)
	var lastErr error
	for _, queryType := range []int{int(dns.TypeA), int(dns.TypeAAAA)} {
		answers, err := a.queryDoHType(ctx, name, queryType)
		if err != nil {
			lastErr = err
			continue
		}
		ips = append(ips, answers...)
	}
	if len(ips) > 0 {
		return ips, nil
	}
	if lastErr != nil && a.system {
		// Keep coverage when public HTTPS is blocked or both providers fail.
		return a.querySystem(ctx, name)
	}
	return ips, nil
}

func (a *Accelerator) queryDoHType(ctx context.Context, name string, queryType int) ([]string, error) {
	var lastErr error
	start := int(a.dohNext.Add(1))
	for attempt := 0; attempt < len(a.dohEndpoints); attempt++ {
		endpoint := a.dohEndpoints[(start+attempt)%len(a.dohEndpoints)]
		u, err := url.Parse(endpoint)
		if err != nil {
			lastErr = err
			continue
		}
		params := u.Query()
		params.Set("name", name)
		params.Set("type", strconv.Itoa(queryType))
		u.RawQuery = params.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := a.dohClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		var parsed dohResponse
		decodeErr := json.NewDecoder(resp.Body).Decode(&parsed)
		_ = resp.Body.Close()
		if decodeErr != nil {
			lastErr = decodeErr
			continue
		}
		if resp.StatusCode != http.StatusOK || parsed.Status == dns.RcodeServerFailure || parsed.Status == dns.RcodeRefused {
			lastErr = fmt.Errorf("DoH %s returned HTTP %d / DNS status %d", endpoint, resp.StatusCode, parsed.Status)
			continue
		}
		ips := make([]string, 0, len(parsed.Answer))
		for _, answer := range parsed.Answer {
			if answer.Type == queryType && net.ParseIP(answer.Data) != nil {
				ips = append(ips, answer.Data)
			}
		}
		return ips, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no DoH endpoint configured")
	}
	return nil, lastErr
}
