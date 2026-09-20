package exec

import (
	"context"
	"net/netip"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/rate"
)

// WithRate injects the platform rate controller (global → scan → group →
// host, cross-scan shared). The executor acquires one token per input item
// before handing the batch to the capability; per-request pacing inside the
// adapter comes from the capability query (architecture §7).
func (e *Executor) WithRate(c *rate.Controller, class rate.Class) *Executor {
	e.rateCtl = c
	e.rateClass = class
	return e
}

// throttle acquires tokens for every input host before the capability call.
// Group derivation: /24 for IPv4 (or /48 for IPv6), registrable domain for
// names — matching the target-group level of ADR 0005.
func (e *Executor) throttle(ctx context.Context, job *model.Job, hosts []string) error {
	if e.rateCtl == nil || !e.rateCtl.Enabled() || len(hosts) == 0 {
		return nil
	}
	for _, h := range hosts {
		if h == "" {
			continue
		}
		dims := rate.Dimensions{ScanID: job.ScanID, Group: groupOf(h), Host: strings.ToLower(h)}
		if err := e.rateCtl.Acquire(ctx, e.rateClass, dims); err != nil {
			return err
		}
	}
	return nil
}

func groupOf(host string) string {
	if ip, err := netip.ParseAddr(strings.TrimSpace(host)); err == nil {
		bits := 48
		if ip.Is4() {
			bits = 24
		}
		return netip.PrefixFrom(ip, bits).Masked().String()
	}
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if root, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
		return root
	}
	return h
}
