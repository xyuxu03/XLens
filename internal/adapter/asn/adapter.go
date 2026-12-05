package asn

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	dnsxlib "github.com/projectdiscovery/dnsx/libs/dnsx"

	"github.com/xyuxu/xlens/internal/capability"
)

type Config struct {
	Resolvers        []string
	Timeout          time.Duration
	QueriesPerMinute float64
	// PrefixSourceURL overrides the announced-prefixes data source (the
	// fixed RIPEstat data API by default). Empty keeps the default; the
	// override exists for tests and self-hosted mirrors, never to widen the
	// scan boundary — the fetch is a plain data-plane HTTPS query performed
	// outside any project scope/proxy decision.
	PrefixSourceURL string
	// HTTPTimeout bounds one announced-prefixes fetch; <=0 uses the default.
	HTTPTimeout time.Duration
	// HTTPClient replaces the announced-prefixes HTTP client (tests inject
	// one bound to a httptest server). nil builds a direct client with
	// HTTPTimeout.
	HTTPClient *http.Client
}

type Adapter struct {
	log      *slog.Logger
	lookup   func(ctx context.Context, name string) ([]string, error)
	limiter  *rate.Limiter
	mu       sync.Mutex
	ipCache  map[string]cachedASN
	asnCache map[uint32]cachedASN
	// announcedPrefixes fetches the prefix list an AS announces (the fixed
	// public data source; see prefixes.go). It is a field so tests can pin
	// the HTTP behavior without network.
	announcedPrefixes func(ctx context.Context, asn uint32) ([]string, error)
}

type cachedASN struct {
	record   *capability.ASNRecord
	expireAt time.Time
}

func New(cfg Config, log *slog.Logger) (*Adapter, error) {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.QueriesPerMinute <= 0 {
		cfg.QueriesPerMinute = 60
	}
	if log == nil {
		log = slog.Default()
	}
	resolvers := cfg.Resolvers
	if len(resolvers) == 0 {
		resolvers = dnsxlib.DefaultOptions.BaseResolvers
	}
	client, err := dnsxlib.New(dnsxlib.Options{
		BaseResolvers: resolvers,
		MaxRetries:    2,
		QuestionTypes: []uint16{mustRequestType("TXT")},
		Timeout:       cfg.Timeout,
	})
	if err != nil {
		return nil, fmt.Errorf("create dns client: %w", err)
	}
	ad := &Adapter{
		log:      log,
		limiter:  rate.NewLimiter(rate.Limit(cfg.QueriesPerMinute/60.0), 1),
		ipCache:  map[string]cachedASN{},
		asnCache: map[uint32]cachedASN{},
	}
	ad.lookup = func(ctx context.Context, name string) ([]string, error) {
		type out struct {
			txt []string
			err error
		}
		ch := make(chan out, 1)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					ch <- out{nil, fmt.Errorf("asn dns panic: %v", r)}
				}
			}()
			data, err := client.QueryMultiple(name)
			if err != nil {
				ch <- out{nil, err}
				return
			}
			ch <- out{data.TXT, nil}
		}()
		select {
		case o := <-ch:
			return o.txt, o.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	ad.announcedPrefixes = newPrefixFetcher(cfg)
	return ad, nil
}

func (a *Adapter) ResolveIP(ctx context.Context, ip string) (*capability.ASNRecord, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return nil, fmt.Errorf("invalid ip %q: %w", ip, err)
	}
	a.mu.Lock()
	if c, ok := a.ipCache[addr.String()]; ok && time.Now().Before(c.expireAt) {
		a.mu.Unlock()
		return c.record, nil
	}
	a.mu.Unlock()

	if err := a.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	probe := reverseAddr(addr) + ".origin.asn.cymru.com"
	txts, err := a.lookup(ctx, probe)
	if err != nil {
		return nil, err
	}
	if len(txts) == 0 {
		return nil, fmt.Errorf("no asn record for %s", addr)
	}
	rec := parseOriginTXT(txts[0])
	if rec == nil {
		return nil, fmt.Errorf("bad asn record %q for %s", txts[0], addr)
	}
	a.mu.Lock()
	a.ipCache[addr.String()] = cachedASN{record: rec, expireAt: time.Now().Add(24 * time.Hour)}
	a.mu.Unlock()
	return rec, nil
}

// ResolveASN returns an AS's metadata (Team Cymru TXT: Org/Country) composed
// with the prefixes the AS announces (the fixed public data source in
// prefixes.go). The prefix list is the primary payload — internal/service's
// expandASNs turns it into CIDR targets — so a prefixes-source failure is a
// hard, descriptive error, never an empty success. The Cymru metadata stays
// best-effort: a metadata outage degrades Org/Country to empty (warn-logged)
// instead of voiding a perfectly good prefix list. Results are cached for
// 24h; failures are never cached.
func (a *Adapter) ResolveASN(ctx context.Context, asn uint32) (*capability.ASNRecord, error) {
	a.mu.Lock()
	if c, ok := a.asnCache[asn]; ok && time.Now().Before(c.expireAt) {
		a.mu.Unlock()
		return c.record, nil
	}
	a.mu.Unlock()

	if err := a.limiter.Wait(ctx); err != nil {
		return nil, err
	}

	// One limiter token covers the whole resolution (the prefixes fetch and
	// the metadata TXT query are two lookups of the same logical query).
	prefixes, err := a.announcedPrefixes(ctx, asn)
	if err != nil {
		return nil, err
	}
	rec := &capability.ASNRecord{ASN: asn, Prefixes: prefixes}

	probe := fmt.Sprintf("as%d.asn.cymru.com", asn)
	txts, err := a.lookup(ctx, probe)
	switch {
	case err != nil:
		a.log.Warn("asn metadata lookup failed; prefixes only", "asn", asn, "err", err)
	case len(txts) == 0:
		a.log.Warn("asn metadata record missing", "asn", asn)
	default:
		if meta := parseASNTXT(txts[0], asn); meta != nil {
			rec.Country = meta.Country
			rec.Org = meta.Org
		} else {
			a.log.Warn("bad asn metadata record", "asn", asn)
		}
	}

	a.mu.Lock()
	a.asnCache[asn] = cachedASN{record: rec, expireAt: time.Now().Add(24 * time.Hour)}
	a.mu.Unlock()
	return rec, nil
}

func reverseAddr(addr netip.Addr) string {
	addr = addr.Unmap()
	if addr.Is4() {
		b := addr.As4()
		return fmt.Sprintf("%d.%d.%d.%d", b[3], b[2], b[1], b[0])
	}
	b := addr.As16()
	var parts []string
	for i := 15; i >= 0; i-- {
		parts = append(parts, fmt.Sprintf("%02x", b[i]))
	}
	return strings.Join(parts, ".")
}

func parseOriginTXT(txt string) *capability.ASNRecord {
	parts := strings.Split(strings.TrimSpace(txt), "|")
	if len(parts) < 2 {
		return nil
	}
	asn, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 32)
	if err != nil || asn == 0 {
		return nil
	}
	rec := &capability.ASNRecord{ASN: uint32(asn)}
	if len(parts) >= 3 {
		rec.Country = strings.TrimSpace(parts[2])
	}
	if len(parts) >= 4 {
		rec.Registry = strings.TrimSpace(parts[3])
	}
	prefix := strings.TrimSpace(parts[1])
	if prefix != "" {
		rec.Prefixes = []string{prefix}
	}
	return rec
}

func parseASNTXT(txt string, asn uint32) *capability.ASNRecord {
	parts := strings.Split(strings.TrimSpace(txt), "|")
	if len(parts) < 2 {
		return nil
	}
	rec := &capability.ASNRecord{ASN: asn}
	if len(parts) >= 2 {
		rec.Country = strings.TrimSpace(parts[1])
	}
	if len(parts) >= 5 {
		rec.Org = strings.TrimSpace(parts[4])
	}
	return rec
}

func mustRequestType(t string) uint16 {
	rt, err := dnsxlib.StringToRequestType(t)
	if err != nil {
		return 0
	}
	return rt
}
