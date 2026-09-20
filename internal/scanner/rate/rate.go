// Package rate implements the hierarchical token-bucket rate controller
// (global → scan → group → host) on top of the ProjectDiscovery ratelimit
// library. Buckets are shared across scans so overlapping scans cannot exceed
// the platform ceiling. See architecture §7 / ADR 0005.
package rate

import (
	"context"
	"math"
	"sync"
	"time"

	pdrate "github.com/projectdiscovery/ratelimit"
)

// Class distinguishes request rate (QPS) from packet rate (PPS).
type Class string

const (
	ClassQPS Class = "qps"
	ClassPPS Class = "pps"
)

// Rate is a per-second rate. Zero means unlimited (no bucket).
type Rate struct {
	PerSecond float64
}

// Config holds per-level, per-class rates. A zero rate disables that level.
type Config struct {
	Global   map[Class]Rate
	PerScan  map[Class]Rate
	PerGroup map[Class]Rate
	PerHost  map[Class]Rate
}

// Dimensions identify the buckets for a single acquire (scan/group/host).
type Dimensions struct {
	ScanID string
	Group  string
	Host   string
}

// DefaultIdleTTL is how long an unused bucket is kept before sweeping.
const DefaultIdleTTL = 10 * time.Minute

type entry struct {
	id       string
	lim      *pdrate.Limiter
	lastUsed time.Time
}

// Controller enforces the configured hierarchical rates.
type Controller struct {
	cfg    Config
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	buckets map[string]*entry
	now     func() time.Time
}

// New builds a Controller. Close must be called to release bucket goroutines.
func New(cfg Config) *Controller {
	ctx, cancel := context.WithCancel(context.Background())
	return &Controller{
		cfg:     cfg,
		ctx:     ctx,
		cancel:  cancel,
		buckets: map[string]*entry{},
		now:     time.Now,
	}
}

// Enabled reports whether any level/class is rate limited.
func (c *Controller) Enabled() bool {
	return len(c.cfg.Global) > 0 || len(c.cfg.PerScan) > 0 || len(c.cfg.PerGroup) > 0 || len(c.cfg.PerHost) > 0
}

// Acquire blocks until tokens are available at every configured level for the
// given class, or ctx is done.
func (c *Controller) Acquire(ctx context.Context, class Class, d Dimensions) error {
	for _, lvl := range []struct {
		name string
		rate Rate
		id   string
	}{
		{"global", c.cfg.Global[class], ""},
		{"scan", c.cfg.PerScan[class], d.ScanID},
		{"group", c.cfg.PerGroup[class], d.Group},
		{"host", c.cfg.PerHost[class], d.Host},
	} {
		if lvl.rate.PerSecond <= 0 || (lvl.name != "global" && lvl.id == "") {
			continue
		}
		if err := take(ctx, c.bucket(lvl.name, class, lvl.id, lvl.rate.PerSecond)); err != nil {
			return err
		}
	}
	return nil
}

func (c *Controller) bucket(level string, class Class, id string, perSec float64) *pdrate.Limiter {
	key := level + "|" + string(class) + "|" + id
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.buckets[key]; ok {
		e.lastUsed = c.now()
		return e.lim
	}
	max := uint(math.Ceil(perSec))
	if max < 1 {
		max = 1
	}
	l := pdrate.New(c.ctx, max, time.Second)
	c.buckets[key] = &entry{id: id, lim: l, lastUsed: c.now()}
	return l
}

// ForgetScan drops buckets belonging to a finished scan and stops their limiters.
func (c *Controller) ForgetScan(scanID string) {
	if scanID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, e := range c.buckets {
		if e.id == scanID {
			e.lim.Stop()
			delete(c.buckets, key)
		}
	}
}

// Sweep removes buckets idle for longer than ttl and stops their limiters.
func (c *Controller) Sweep(ttl time.Duration) int {
	if ttl <= 0 {
		ttl = DefaultIdleTTL
	}
	cutoff := c.now().Add(-ttl)
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for key, e := range c.buckets {
		if e.lastUsed.Before(cutoff) {
			e.lim.Stop()
			delete(c.buckets, key)
			n++
		}
	}
	return n
}

// Buckets returns the current number of live buckets (for tests/metrics).
func (c *Controller) Buckets() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.buckets)
}

// Close stops all limiters.
func (c *Controller) Close() {
	c.cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, e := range c.buckets {
		e.lim.Stop()
		delete(c.buckets, key)
	}
}

// take consumes one token, honoring ctx. A blocked wait spawns one goroutine
// that exits once a token arrives (bounded leak per cancelled wait). We do not
// use CanTake as a fast path: the counter races with actual sends, so Take is
// the only source of truth.
func take(ctx context.Context, l *pdrate.Limiter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		l.Take()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
