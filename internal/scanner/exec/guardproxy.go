package exec

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/netx"
)

// Guard proxies are pooled per (enforcement, upstream): a job must never see
// a fresh loopback URL per execution (listener churn), and jobs sharing an
// enforcement payload can share one listener safely (audit P0-1/P0-2).
//
// 批次 4: the pool is reference-counted and idle-reaped. A long-lived server
// running many projects (each with its own scope/egress combo) used to leak
// one loopback listener per combo forever. Now the listener closes after
// guardProxyIdleGrace with zero holders; the next job rebuilds it on demand.
// Reaping is safe because no pooled runner caches a guard URL: subfinder's
// adapter pool is keyed on the raw upstream proxy, nuclei's pooled engines
// run unproxied, and the proxied nuclei path is a job-scoped singleEngine.
const guardProxyIdleGrace = 10 * time.Minute

// pooledGuard is one pooled listener with its live-job reference count.
type pooledGuard struct {
	p *netx.GuardProxy

	mu     sync.Mutex
	refs   int
	closed bool
}

var guardProxies sync.Map // key string -> *pooledGuard

// guardProxyURL returns the loopback proxy URL enforcing g on every engine
// hop (redirects, crawl expansion, template requests), chained to the job's
// effective upstream proxy, plus the release the job must defer while it
// holds the URL.
func guardProxyURL(g guard, upstream string) (string, func(), error) {
	key := upstream + "\x00" + g.key()
	for {
		v, ok := guardProxies.Load(key)
		if !ok {
			p, err := netx.StartGuardProxyWithRules(g.rules(upstream), upstream)
			if err != nil {
				return "", nil, fmt.Errorf("start guard proxy: %w", err)
			}
			e := &pooledGuard{p: p, refs: 1}
			if actual, loaded := guardProxies.LoadOrStore(key, e); loaded {
				p.Close() // lost the race; the pooled one wins
				v = actual
			} else {
				return p.URL(), e.releaseFunc(key), nil
			}
		}
		e := v.(*pooledGuard)
		e.mu.Lock()
		if e.closed {
			// Reaped between Load and Lock (already off the map); retry.
			e.mu.Unlock()
			continue
		}
		e.refs++
		e.mu.Unlock()
		// Re-check the mapping: the entry may have been reaped (removed and
		// closed) after our Load but before the lock. If the map no longer
		// points at e, our ref would hold a dead listener — drop it and retry.
		if cur, ok := guardProxies.Load(key); !ok || cur != v {
			e.releaseFunc(key)()
			continue
		}
		return e.p.URL(), e.releaseFunc(key), nil
	}
}

// releaseFunc returns the release for one acquired reference.
func (e *pooledGuard) releaseFunc(key string) func() {
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.refs > 0 {
			e.refs--
		}
		if e.refs == 0 && !e.closed {
			// Last holder out: close the listener after the idle grace,
			// unless another job re-acquires first (which cancels the reap
			// by bumping refs before the timer fires).
			time.AfterFunc(guardProxyIdleGrace, func() { e.reap(key) })
		}
	}
}

// reap closes the listener when the entry is still idle. Removal from the
// map happens under the entry lock, so an acquire that finds the entry
// mapped can always take its ref before the close.
func (e *pooledGuard) reap(key string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.refs != 0 || e.closed {
		return
	}
	guardProxies.CompareAndDelete(key, e)
	e.closed = true
	e.p.Close()
}

// key is a canonical fingerprint of the guard's rule set, used to pool guard
// proxies across jobs sharing an enforcement payload.
func (g guard) key() string {
	var b strings.Builder
	if g.egress != nil {
		fmt.Fprintf(&b, "dp=%v;dm=%v;", g.egress.DenyPrivate, g.egress.DenyMetadata)
		allow := make([]string, 0, len(g.egress.AllowCIDRs))
		deny := make([]string, 0, len(g.egress.DenyCIDRs))
		for _, p := range g.egress.AllowCIDRs {
			allow = append(allow, p.String())
		}
		for _, p := range g.egress.DenyCIDRs {
			deny = append(deny, p.String())
		}
		sort.Strings(allow)
		sort.Strings(deny)
		b.WriteString("a=" + strings.Join(allow, ",") + ";d=" + strings.Join(deny, ",") + ";")
	}
	blocked := append([]string(nil), g.blockedDomains...)
	sort.Strings(blocked)
	b.WriteString("bd=" + strings.Join(blocked, ",") + ";")
	if g.scope != nil {
		doms := g.scope.Domains()
		cidrs := g.scope.CIDRs()
		sort.Strings(doms)
		sort.Strings(cidrs)
		b.WriteString("sd=" + strings.Join(doms, ",") + ";sc=" + strings.Join(cidrs, ","))
	}
	return b.String()
}
