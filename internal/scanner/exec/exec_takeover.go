package exec

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// Takeover builds an Executor for the takeover capability: resolve records
// (CNAME + wildcard flags) are checked against provider fingerprints, and
// confirmed takeovers reduce straight to vulnerability findings. Terminal
// capability — no stage output records (toRecords returns nil).
//
// The HTTP client is built per job from the SAME enforcement payload as
// every other web capability: netx.GuardedClient with the guard's rules
// (per-request destination validation + per-redirect-hop checks, chained to
// the job's upstream proxy). Project auth material (Cookie/Authorization)
// is deliberately NOT attached — takeover probes must stay unauthenticated.
// The wildcard verdict rides the resolve record; when the resolve stage did
// not evaluate the zone, the optional dnsx wildcard hook decides.
func Takeover(d capability.TakeoverDetector, resolver capability.DomainResolver, base capability.TakeoverQuery) *Executor {
	e := &Executor{capability: "takeover"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		recs, err := decode[model.ResolveRecord](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		if err != nil {
			return err
		}
		g := guardOf(jp.Enforcement)
		var (
			candidates []model.ResolveRecord
			hosts      []string
		)
		for _, r := range recs {
			if r.Name == "" || r.CNAME == "" {
				continue // no CNAME → nothing to match against provider rules
			}
			if !g.hostAllowed(r.Name) {
				continue
			}
			candidates = append(candidates, r)
			hosts = append(hosts, r.Name)
		}
		if len(candidates) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "takeover", 0, emit)
		if err != nil {
			return err
		}
		// Job-scoped guarded client: the transport validates every
		// destination (scope + egress) and every redirect hop before any
		// packet leaves, and rides the job's upstream proxy when present.
		client, err := netx.GuardedClient(jobClient(jp.Timeout), jp.ProxyURL, g.rules(jp.ProxyURL))
		if err != nil {
			return fmt.Errorf("takeover guarded client: %w", err)
		}

		q := base
		q.Client = client
		q.WildcardHook = takeoverWildcardHook(resolver)
		for _, r := range candidates {
			jq := q
			jq.Domain = r.Name
			jq.CNAME = r.CNAME
			jq.Wildcard = &capability.WildcardVerdict{Wildcard: r.Wildcard}
			res, derr := d.Detect(ctx, jq)
			if derr != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// One failed check must not abort the stage; the failure
				// stays visible in the scan log instead.
				slog.Warn("takeover check failed", "domain", r.Name, "err", derr)
				continue
			}
			// Only confirmed results are emitted; not_vulnerable /
			// inconclusive / wildcard_zone never become findings (the
			// reducer re-checks the status anyway).
			if res.Status == "confirmed" && res.Finding != nil {
				if err := em(res); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return e
}

// takeoverWildcardHook adapts the dnsx wildcard probe (zone-keyed) to the
// capability hook. Candidates are rare (CNAME matches), so one extra DNS
// probe per candidate is cheap.
func takeoverWildcardHook(resolver capability.DomainResolver) capability.WildcardHook {
	if resolver == nil {
		return nil
	}
	return func(ctx context.Context, domain string) (capability.WildcardVerdict, error) {
		zone := wildcardZone(domain)
		w, err := resolver.IsWildcard(ctx, zone)
		if err != nil {
			return capability.WildcardVerdict{}, err
		}
		return capability.WildcardVerdict{Wildcard: w}, nil
	}
}

// wildcardZone reduces a name to its registrable root (the zone a wildcard
// probe must hit); falls back to the name itself when publicsuffix fails.
func wildcardZone(name string) string {
	name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if root, err := publicsuffix.EffectiveTLDPlusOne(name); err == nil {
		return root
	}
	return name
}

// jobClient is a zero-behavior base client carrying the job timeout;
// GuardedClient clones it and installs the guarded transport plus redirect
// checks. Never http.DefaultClient (shared-state mutation and no timeout).
func jobClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout}
}

// URLHistory builds an Executor for the url_history capability: the
// ORIGINAL target-set domains are queried against public archives, and the
// archived URLs become stage records that only http_probe consumes for a
// liveness check.
//
// The archive client deliberately does NOT enforce the project scope:
// archive APIs (web.archive.org, otx.alienvault.cloud) are public internet,
// so it runs the netx public-only boundary (no private/link-local/metadata
// space) further constrained by the operator's deny lists. Traffic still
// rides the job's upstream proxy when one is configured.
func URLHistory(f capability.URLHistorySource, base capability.URLHistoryQuery) *Executor {
	e := &Executor{capability: "url_history"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.Target](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		if err != nil {
			return err
		}
		g := guardOf(jp.Enforcement)
		var (
			domains []string
			hosts   []string
		)
		for _, t := range targets {
			// Original domain/host targets only: fanning out over brute or
			// resolved subdomains would multiply public-archive traffic by
			// the size of the candidate set.
			if t.Type != model.TargetDomain && t.Type != model.TargetSubdomain {
				continue
			}
			host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(t.Value), "."))
			if host == "" || !g.hostAllowed(host) {
				continue
			}
			domains = append(domains, host)
			hosts = append(hosts, host)
		}
		if len(domains) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "url_history", 0, emit)
		if err != nil {
			return err
		}
		client, err := netx.GuardedClient(jobClient(jp.Timeout), jp.ProxyURL, publicIntelRules(g))
		if err != nil {
			return fmt.Errorf("urlhistory public-intel client: %w", err)
		}

		q := base
		q.Client = client
		for _, d := range domains {
			jq := q
			jq.Domain = d
			if err := f.Fetch(ctx, jq, func(rec capability.URLHistoryRecord) error { return em(rec) }); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				// One failed archive query never blocks the scan: the shim
				// returns an aggregated error when ALL sources failed, the
				// executor logs it and moves to the next target. The
				// archive stage is optional + continue-on-failure, so the
				// http stage always runs afterwards regardless.
				slog.Warn("urlhistory query failed", "domain", d, "err", err)
				continue
			}
		}
		return nil
	}
	return e
}

// publicIntelRules composes the public-intel egress boundary: public space
// only (netx.PublicOnlyRules) further constrained by the operator's explicit
// deny CIDRs. Egress ALLOW CIDRs are deliberately NOT applied — they open
// internal space for scan targets, never for public archive calls.
func publicIntelRules(g guard) netx.Rules {
	rules := netx.PublicOnlyRules()
	base := rules.AllowIP
	rules.AllowIP = func(ip netip.Addr) bool {
		if !base(ip) {
			return false
		}
		if g.egress != nil {
			for _, p := range g.egress.DenyCIDRs {
				if p.Contains(ip) {
					return false
				}
			}
		}
		return true
	}
	rules.Key = "public-intel"
	return rules
}
