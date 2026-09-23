package asn

import (
	"context"
	"fmt"
	"log/slog"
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
}

type Adapter struct {
	log      *slog.Logger
	lookup   func(ctx context.Context, name string) ([]string, error)
	limiter  *rate.Limiter
	mu       sync.Mutex
	ipCache  map[string]cachedASN
	asnCache map[uint32]cachedASN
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
	return &Adapter{
		log: log,
		lookup: func(ctx context.Context, name string) ([]string, error) {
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
		},
		limiter:  rate.NewLimiter(rate.Limit(cfg.QueriesPerMinute/60.0), 1),
		ipCache:  map[string]cachedASN{},
		asnCache: map[uint32]cachedASN{},
	}, nil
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
	probe := fmt.Sprintf("as%d.asn.cymru.com", asn)
	txts, err := a.lookup(ctx, probe)
	if err != nil {
		return nil, err
	}
	if len(txts) == 0 {
		return nil, fmt.Errorf("no record for AS%d", asn)
	}
	rec := parseASNTXT(txts[0], asn)
	if rec == nil {
		return nil, fmt.Errorf("bad asn record %q for AS%d", txts[0], asn)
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
