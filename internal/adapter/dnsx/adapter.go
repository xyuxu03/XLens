package dnsx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	dnsxlib "github.com/projectdiscovery/dnsx/libs/dnsx"
	"github.com/projectdiscovery/retryabledns"

	"github.com/xyuxu/xlens/internal/adapter/adapterpool"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/cdn"
)

type Config struct {
	Resolvers   []string
	Timeout     time.Duration
	MaxRetries  int
	Concurrency int
}

func DefaultConfig() Config {
	return Config{Timeout: 5 * time.Second, MaxRetries: 4, Concurrency: 16}
}

type Adapter struct {
	cfg      Config
	log      *slog.Logger
	base     *dnsxlib.DNSX
	clients  *adapterpool.Pool[*dnsxlib.DNSX]
	wcMu     sync.Mutex
	wildcard map[string]wildcardEntry
	// acc accelerates large bulk resolves through an external binary
	// (pure-Go bulkdns); nil = native path only. accMin is the batch
	// size above which the accelerator is engaged.
	acc    bulkAccelerator
	accMin int
	// cdnMatcher is the optional custom CDN snapshot. It is installed during
	// startup, before workers begin resolving names.
	cdnMatcher cdn.MatchFunc
	// queryMultiple is a test seam for resolver failure semantics. Production
	// always uses dnsx's QueryMultiple.
	queryMultiple func(*dnsxlib.DNSX, string) (*retryabledns.DNSData, error)
}

// bulkAccelerator resolves a whole name batch in one external process and
// returns the hit set (names with any answer).
type bulkAccelerator interface {
	BulkResolve(ctx context.Context, names, resolvers []string) (map[string][]string, error)
}

// WithAccelerator wires the bulk accelerator for batches of at least min
// names. Small batches stay native; nil accelerator keeps the pure-Go path.
func (a *Adapter) WithAccelerator(acc bulkAccelerator, min int) *Adapter {
	if acc == nil || min <= 0 {
		return a
	}
	a.acc = acc
	a.accMin = min
	return a
}

// SetMatcher injects custom CDN rules without coupling this adapter to the
// service or storage layers. Built-in dnsx detections always take precedence.
func (a *Adapter) SetMatcher(matcher cdn.MatchFunc) *Adapter {
	a.cdnMatcher = matcher
	return a
}

type wildcardEntry struct {
	value    bool
	expireAt time.Time
}

// defaultResolvers prefers the operating system's DNS configuration. Public
// resolvers remain a fallback, not the default: many server and VPN
// environments block outbound UDP/53 while the OS resolver works normally.
func defaultResolvers() []string {
	if resolvers := readSystemResolvers("/etc/resolv.conf"); len(resolvers) > 0 {
		return resolvers
	}
	return append([]string(nil), dnsxlib.DefaultOptions.BaseResolvers...)
}

func readSystemResolvers(path string) []string {
	cfg, err := dns.ClientConfigFromFile(path)
	if err != nil {
		return nil
	}
	port := cfg.Port
	if port == "" {
		port = "53"
	}
	out := make([]string, 0, len(cfg.Servers))
	for _, server := range cfg.Servers {
		if net.ParseIP(server) == nil {
			continue
		}
		out = append(out, net.JoinHostPort(server, port))
	}
	return out
}

func New(cfg Config, log *slog.Logger) (*Adapter, error) {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = 4
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 16
	}
	if log == nil {
		log = slog.Default()
	}
	resolvers := cfg.Resolvers
	if len(resolvers) == 0 {
		resolvers = defaultResolvers()
	}
	// Keep the effective defaults on the adapter so per-job queries and the
	// bulk accelerator use the same OS resolver path as the native client.
	cfg.Resolvers = append([]string(nil), resolvers...)
	opts := dnsxlib.Options{
		BaseResolvers: resolvers,
		MaxRetries:    cfg.MaxRetries,
		QuestionTypes: []uint16{mustRequestType("A")},
		Timeout:       cfg.Timeout,
		Hostsfile:     true,
		// CdnCheck uses the client's CDN provider database. Without OutputCDN
		// that database is nil and the DNS CDN switch can never detect a hit.
		OutputCDN: true,
	}
	base, err := dnsxlib.New(opts)
	if err != nil {
		return nil, fmt.Errorf("create dnsx client: %w", err)
	}
	return &Adapter{cfg: cfg, log: log, base: base, clients: adapterpool.New[*dnsxlib.DNSX](), wildcard: map[string]wildcardEntry{}}, nil
}

// defaultQueryTypes is the question type set for queries that do not pin
// explicit types: A + AAAA, so IPv6-only names still resolve (both address
// families are already kept on the result). Explicit q.Types are preserved
// verbatim — other record types' behavior must not change.
func defaultQueryTypes() []string {
	return []string{"A", "AAAA"}
}

// withDefaultTypes fills an omitted type list with the A+AAAA default;
// explicit lists pass through verbatim.
func withDefaultTypes(types []string) []string {
	if len(types) == 0 {
		return defaultQueryTypes()
	}
	return types
}

// toQuestionTypes maps record-type names to dnsx question codes. An unknown
// name is a hard query error (existing behavior).
func toQuestionTypes(types []string) ([]uint16, error) {
	questionTypes := make([]uint16, 0, len(types))
	for _, t := range types {
		rt, err := dnsxlib.StringToRequestType(t)
		if err != nil {
			return nil, fmt.Errorf("bad question type %q: %w", t, err)
		}
		questionTypes = append(questionTypes, rt)
	}
	return questionTypes, nil
}

// dnsPoolKey builds the client pool key. It MUST be derived from the same
// defaulted type list the client is constructed with, so an implicit-default
// query and an explicit A+AAAA query share one pooled client.
func dnsPoolKey(resolvers, types []string, timeout time.Duration) string {
	return strings.Join(resolvers, ",") + "|" + strings.Join(types, ",") + "|" + timeout.String()
}

func (a *Adapter) Resolve(ctx context.Context, q capability.ResolveQuery, emit func(capability.ResolveResult) error) error {
	types := withDefaultTypes(q.Types)
	questionTypes, err := toQuestionTypes(types)
	if err != nil {
		return err
	}
	resolvers := q.Resolvers
	if len(resolvers) == 0 {
		resolvers = a.cfg.Resolvers
	}
	if len(resolvers) == 0 {
		resolvers = defaultResolvers()
	}
	timeout := q.Timeout
	if timeout <= 0 {
		timeout = a.cfg.Timeout
	}
	// Pool per (resolvers, types, timeout): a stage's jobs share options, so
	// the client is reused across jobs instead of rebuilt every call
	// (architecture §12.3). One client is checked out exclusively per job.
	poolKey := dnsPoolKey(resolvers, types, timeout)
	item, err := a.clients.Acquire(poolKey, func() (*dnsxlib.DNSX, error) {
		return dnsxlib.New(dnsxlib.Options{
			BaseResolvers: resolvers,
			MaxRetries:    a.cfg.MaxRetries,
			QuestionTypes: questionTypes,
			Timeout:       timeout,
			Hostsfile:     true,
			QueryAll:      true,
			OutputCDN:     q.CDNCheck,
		})
	})
	if err != nil {
		return fmt.Errorf("create dnsx client: %w", err)
	}
	client := item.Val
	defer a.clients.Release(item)

	concurrency := q.Concurrency
	if concurrency <= 0 {
		concurrency = a.cfg.Concurrency
	}
	if concurrency > len(q.Names) {
		concurrency = len(q.Names)
	}
	if concurrency < 1 {
		concurrency = 1
	}

	names := q.Names

	// Optional bulk acceleration (ADR 0012 §B): a large batch goes through
	// the in-process bulk resolver (bulkdns) first; only the hit set is then enriched
	// (CNAME/CDN/wildcard checks stay native dnsx per hit — the correctness
	// gates are never skipped). Failures fall back to the native path.
	if a.acc != nil && len(names) >= a.accMin {
		if hits, err := a.acc.BulkResolve(ctx, names, resolvers); err != nil {
			// Never start a second resolver on an already cancelled job. Apart
			// from wasting work, that turned one deadline into two executions
			// and obscured the real failure with another context error.
			if ctx.Err() != nil {
				return ctx.Err()
			}
			a.log.Warn("bulk acceleration failed, falling back to native resolve", "err", err)
		} else {
			if err := a.emitHits(ctx, client, hits, q, emit); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return nil
		}
	}

	workCtx, stopWork := context.WithCancel(ctx)
	defer stopWork()
	jobs := make(chan string)
	var wg sync.WaitGroup
	var emitMu sync.Mutex
	var emitErr error
	fail := func(err error) {
		emitMu.Lock()
		if emitErr == nil {
			emitErr = err
		}
		emitMu.Unlock()
		stopWork()
	}
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					a.log.Error("dnsx worker panic", "panic", r)
					fail(fmt.Errorf("dnsx panic: %v", r))
				}
			}()
			for name := range jobs {
				if workCtx.Err() != nil {
					return
				}
				result, ok, err := a.resolveOne(workCtx, client, name, q)
				if err != nil {
					fail(fmt.Errorf("resolve %s: %w", name, err))
					return
				}
				if !ok {
					continue
				}
				emitMu.Lock()
				if emitErr == nil {
					if err := emit(result); err != nil {
						emitErr = err
						stopWork()
					}
				}
				emitMu.Unlock()
			}
		}()
	}
feed:
	for _, name := range names {
		select {
		case jobs <- name:
		case <-workCtx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	return emitErr
}

// resolveOne runs the native per-name record build (shared by the worker
// pool and the accelerated hit enrichment). ok=false means "no answer, not
// an asset" — standard bruteforce hygiene.
func (a *Adapter) resolveOne(ctx context.Context, client *dnsxlib.DNSX, name string, q capability.ResolveQuery) (capability.ResolveResult, bool, error) {
	res, err := a.query(ctx, client, name)
	if err != nil {
		return capability.ResolveResult{}, false, err
	}
	if res == nil {
		return capability.ResolveResult{}, false, nil
	}
	result := capability.ResolveResult{
		Name: name,
		// Keep both families: a custom IPv6 CDN prefix must still match when
		// the name also has an A record (and reducers should retain both).
		IPs:   append(append(make([]string, 0, len(res.A)+len(res.AAAA)), res.A...), res.AAAA...),
		CNAME: firstOrEmpty(res.CNAME),
		PTRs:  res.PTR,
	}
	// No answer (NXDOMAIN / empty response) is not an asset: skip it
	// so brute-force candidates do not flood the graph (the reducer
	// drops it too, this avoids the round-trip).
	if len(result.IPs) == 0 && result.CNAME == "" && len(result.PTRs) == 0 {
		return result, false, nil
	}
	if q.CDNCheck && len(result.IPs) > 0 {
		if ok, cdnName, err := a.base.CdnCheck(name); err == nil && ok {
			result.IsCDN = true
			result.CDNName = cdnName
		}
	}
	a.applyCustomCDN(&result)
	if q.DropWildcard && len(result.IPs) > 0 {
		zone, ok := parentZone(name)
		if ok {
			isW, err := a.IsWildcard(ctx, zone)
			if err != nil {
				return capability.ResolveResult{}, false, err
			}
			result.Wildcard = isW
		}
	}
	return result, true, nil
}

func (a *Adapter) applyCustomCDN(result *capability.ResolveResult) {
	if a.cdnMatcher == nil {
		return
	}
	cnames := []string(nil)
	if result.CNAME != "" {
		cnames = []string{result.CNAME}
	}
	provider, ok := a.cdnMatcher(result.IPs, cnames)
	if !ok {
		return
	}
	// Merge custom evidence with dnsx rather than replacing a built-in name.
	if !result.IsCDN || strings.TrimSpace(result.CDNName) == "" {
		result.CDNName = provider
	}
	result.IsCDN = true
}

// emitHits enriches and emits the accelerated hit set (deterministic order).
func (a *Adapter) emitHits(ctx context.Context, client *dnsxlib.DNSX, hits map[string][]string, q capability.ResolveQuery, emit func(capability.ResolveResult) error) error {
	if len(hits) == 0 {
		// The bulk resolver found nothing — that IS the answer for a brute
		// batch (all candidates NXDOMAIN): report an empty result set; a
		// native fallback would find no more with the same resolvers.
		return nil
	}
	for _, name := range sortedNames(hits) {
		if err := ctx.Err(); err != nil {
			return err
		}
		// The hit set is much smaller than the candidate set: enrich each
		// hit through the native client (full record + CDN + wildcard).
		result, ok, err := a.resolveOne(ctx, client, name, q)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", name, err)
		}
		if !ok {
			continue
		}
		if err := emit(result); err != nil {
			return err
		}
	}
	return nil
}

func sortedNames(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (a *Adapter) query(ctx context.Context, client *dnsxlib.DNSX, name string) (*retryabledns.DNSData, error) {
	type out struct {
		data *retryabledns.DNSData
		err  error
	}
	ch := make(chan out, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- out{nil, fmt.Errorf("dnsx query panic: %v", r)}
			}
		}()
		if a.queryMultiple != nil {
			data, err := a.queryMultiple(client, name)
			ch <- out{data, err}
			return
		}
		data, err := client.QueryMultiple(name)
		ch <- out{data, err}
	}()
	select {
	case o := <-ch:
		return o.data, o.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (a *Adapter) IsWildcard(ctx context.Context, domain string) (bool, error) {
	a.wcMu.Lock()
	if entry, ok := a.wildcard[domain]; ok && time.Now().Before(entry.expireAt) {
		a.wcMu.Unlock()
		return entry.value, nil
	}
	a.wcMu.Unlock()

	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return false, err
	}
	probe := hex.EncodeToString(buf) + "." + domain
	type lookupResult struct {
		ips []string
		err error
	}
	ch := make(chan lookupResult, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- lookupResult{err: fmt.Errorf("dnsx wildcard panic: %v", r)}
			}
		}()
		ips, err := a.base.Lookup(probe)
		ch <- lookupResult{ips: ips, err: err}
	}()
	select {
	case result := <-ch:
		if result.err != nil && result.err.Error() != "no ips found" { // NXDOMAIN/NODATA
			return false, result.err
		}
		value := len(result.ips) > 0
		a.wcMu.Lock()
		a.wildcard[domain] = wildcardEntry{value: value, expireAt: time.Now().Add(10 * time.Minute)}
		a.wcMu.Unlock()
		return value, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func parentZone(name string) (string, bool) {
	i := strings.Index(name, ".")
	if i <= 0 || i >= len(name)-1 {
		return "", false
	}
	return name[i+1:], true
}

func firstOrEmpty(in []string) string {
	if len(in) == 0 {
		return ""
	}
	return in[0]
}

func mustRequestType(t string) uint16 {
	rt, err := dnsxlib.StringToRequestType(t)
	if err != nil {
		return 0
	}
	return rt
}
