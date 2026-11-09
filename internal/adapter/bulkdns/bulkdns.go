// Package bulkdns provides a pure-Go bulk resolve accelerator used for large
// bruteforce batches. It replaces the old external massdns binary: the same
// hit-set contract (name → A/AAAA answers), no process to install, no temp
// files. shuffledns was evaluated for this role but is itself a wrapper
// around the massdns binary, so it would not have removed the dependency.
package bulkdns

import (
	"context"
	"log/slog"
	"sync"

	"github.com/miekg/dns"
	"github.com/projectdiscovery/retryabledns"
)

// Accelerator resolves large name batches with a worker pool over the shared
// retryabledns client. Hits are enriched individually by the native dnsx
// adapter afterwards (CNAME/CDN/wildcard gates stay there).
type Accelerator struct {
	log         *slog.Logger
	concurrency int
	maxRetries  int
}

// New builds the accelerator; concurrency defaults to 64 workers.
func New(log *slog.Logger, concurrency int) *Accelerator {
	if log == nil {
		log = slog.Default()
	}
	if concurrency <= 0 {
		concurrency = 64
	}
	return &Accelerator{log: log, concurrency: concurrency, maxRetries: 2}
}

// BulkResolve resolves names (A + AAAA) and returns only the hits. Empty
// resolver list falls back to retryabledns's bundled public resolvers.
func (a *Accelerator) BulkResolve(ctx context.Context, names, resolvers []string) (map[string][]string, error) {
	hits := make(map[string][]string)
	if len(names) == 0 {
		return hits, nil
	}
	client, err := retryabledns.New(resolvers, a.maxRetries)
	if err != nil {
		return nil, err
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
				data, err := client.QueryMultiple(name, []uint16{dns.TypeA, dns.TypeAAAA})
				if err != nil || data == nil {
					continue
				}
				ips := append(append([]string{}, data.A...), data.AAAA...)
				if len(ips) == 0 {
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
