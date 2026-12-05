package runtimecrawl

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// TestNewDefaults pins the conservative defaults: a runtime crawl must never
// silently turn into an unbounded browser walk.
func TestNewDefaults(t *testing.T) {
	a := New(Config{}, nil)
	require.Equal(t, defaultMaxDepth, a.cfg.MaxDepth)
	require.Equal(t, defaultMaxPages, a.cfg.MaxPages)
	require.Equal(t, defaultMaxResults, a.cfg.MaxResults)
	require.Equal(t, defaultMaxInteractions, a.cfg.MaxInteractions)
	require.Equal(t, defaultMaxClicksPerPage, a.cfg.MaxClicksPerPage)
	require.Equal(t, defaultPageTimeout, a.cfg.PageTimeout)
	require.Equal(t, defaultNetworkIdle, a.cfg.NetworkIdle)
	require.Equal(t, defaultTotalTimeout, a.cfg.TotalTimeout)
	require.NotNil(t, a.log)

	custom := New(Config{
		MaxDepth: 1, MaxPages: 2, MaxResults: 3, MaxInteractions: 4,
		MaxClicksPerPage: 5, MaxSimilar: 6,
		PageTimeout: 7 * time.Second, NetworkIdle: 8 * time.Second, TotalTimeout: 9 * time.Second,
	}, nil)
	require.Equal(t, 1, custom.cfg.MaxDepth)
	require.Equal(t, 9*time.Second, custom.cfg.TotalTimeout)
}

func TestResolveBudget(t *testing.T) {
	a := New(Config{}, nil)

	// Query budgets win where the contract has them.
	b := a.resolveBudget(capability.CrawlQuery{MaxPages: 3, MaxResults: 7, Timeout: 30 * time.Second})
	require.Equal(t, 3, b.pages)
	require.Equal(t, 7, b.results)
	require.Equal(t, 30*time.Second, b.total)
	require.Equal(t, defaultMaxDepth, b.depth)
	require.Equal(t, defaultMaxInteractions, b.interactions)

	// Depth is a conservative adapter-side cap: queries can only lower it,
	// never raise it beyond the config ceiling.
	b = a.resolveBudget(capability.CrawlQuery{Depth: 99})
	require.Equal(t, defaultMaxDepth, b.depth)
	b = a.resolveBudget(capability.CrawlQuery{Depth: 1})
	require.Equal(t, 1, b.depth)

	// Rate limit becomes an inter-visit delay.
	b = a.resolveBudget(capability.CrawlQuery{RateLimit: 2})
	require.Equal(t, 500*time.Millisecond, b.delay)
}

func TestAdapterImplementsCapability(t *testing.T) {
	var c capability.WebCrawler = New(Config{}, nil)
	require.NotNil(t, c)
	require.Equal(t, "runtime", SourceRuntime)
}

func TestParseScopeRejectsBeforeBrowserLaunch(t *testing.T) {
	a := New(Config{}, nil)
	// An invalid root or exclusion must fail BEFORE Chrome is spawned —
	// launch failure and policy failure both return explicit errors; there
	// is no silent empty success path. (The call never reaches emit here.)
	err := a.Crawl(context.Background(), capability.CrawlQuery{Root: "https://example.com", OutOfScope: []string{"["}}, nil)
	require.ErrorContains(t, err, "out-of-scope pattern")
	require.ErrorContains(t, err, "runtimecrawl:")

	err = a.Crawl(context.Background(), capability.CrawlQuery{Root: "file:///etc/passwd"}, nil)
	require.ErrorContains(t, err, "root")
}
