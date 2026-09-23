package exec

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/xyuxu/xlens/internal/netx"
)

// Guard proxies are pooled per (enforcement, upstream): engines that cache
// per proxy URL (nuclei's pooled engines) must never see a fresh URL per job
// — that would rebuild the 13k-template engine on every job. The guard rule
// is identical for all jobs sharing an enforcement payload, so sharing the
// loopback proxy is safe (audit P0-1/P0-2).
var guardProxies sync.Map // key string -> *netx.GuardProxy

// guardProxyURL returns the loopback proxy URL enforcing g on every engine
// hop (redirects, crawl expansion, template requests), chained to the job's
// effective upstream proxy.
func guardProxyURL(g guard, upstream string) (string, error) {
	key := upstream + "\x00" + g.key()
	if v, ok := guardProxies.Load(key); ok {
		return v.(*netx.GuardProxy).URL(), nil
	}
	p, err := netx.StartGuardProxy(g.hostAllowed, upstream)
	if err != nil {
		return "", fmt.Errorf("start guard proxy: %w", err)
	}
	actual, loaded := guardProxies.LoadOrStore(key, p)
	if loaded {
		p.Close() // lost the race; the pooled one wins
	}
	return actual.(*netx.GuardProxy).URL(), nil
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
	if g.scope != nil {
		doms := g.scope.Domains()
		cidrs := g.scope.CIDRs()
		sort.Strings(doms)
		sort.Strings(cidrs)
		b.WriteString("sd=" + strings.Join(doms, ",") + ";sc=" + strings.Join(cidrs, ","))
	}
	return b.String()
}
