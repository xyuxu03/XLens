package exec

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/merger"
)

// guardFor builds a guard with a per-test egress fingerprint (distinct rule
// sets keep the package-global pool entries from bleeding across tests).
func guardFor(denyPrivate bool) guard {
	return guard{egress: &merger.EgressPolicy{DenyPrivate: denyPrivate, DenyMetadata: true}}
}

func guardKey(g guard) string { return "\x00" + g.key() }

func TestGuardProxyPoolReusesAndReaps(t *testing.T) {
	g := guardFor(true)
	key := guardKey(g)

	// Two acquires share one listener (pooling, no churn).
	u1, r1, err := guardProxyURL(g, "")
	require.NoError(t, err)
	u2, r2, err := guardProxyURL(g, "")
	require.NoError(t, err)
	require.Equal(t, u1, u2, "identical guard rules share one pooled listener")

	// The pool entry is live and re-usable after releases (grace not elapsed).
	r1()
	r2()
	u3, r3, err := guardProxyURL(g, "")
	require.NoError(t, err)
	require.Equal(t, u1, u3, "idle entry within the grace is reused")
	r3()

	// Force the idle reap: the entry leaves the pool and the listener closes.
	v, ok := guardProxies.Load(key)
	require.True(t, ok)
	entry := v.(*pooledGuard)
	entry.reap(key)
	_, ok = guardProxies.Load(key)
	require.False(t, ok, "reaped entry is off the pool")

	// A stale (double) release after the reap is a safe no-op.
	r3()

	// The next job gets a fresh listener.
	u4, r4, err := guardProxyURL(g, "")
	require.NoError(t, err)
	require.NotEqual(t, u1, u4, "a new listener is bound after the reap")
	r4()
}

func TestGuardProxyPoolReapAbortsWhenReacquired(t *testing.T) {
	g := guardFor(false)
	key := guardKey(g)

	u1, r1, err := guardProxyURL(g, "")
	require.NoError(t, err)
	r1() // refs → 0: idle timer armed

	// A new job re-acquires before the grace elapses.
	u2, r2, err := guardProxyURL(g, "")
	require.NoError(t, err)
	require.Equal(t, u1, u2)

	v, _ := guardProxies.Load(key)
	entry := v.(*pooledGuard)
	entry.reap(key) // timer fires but refs > 0 → must abort

	_, ok := guardProxies.Load(key)
	require.True(t, ok, "reap aborted: the entry is still serving")
	require.False(t, entryClosed(entry), "listener not closed while a job holds it")

	r2()            // refs → 0 again
	entry.reap(key) // now reaps
	_, ok = guardProxies.Load(key)
	require.False(t, ok, "second reap with zero refs goes through")
	require.True(t, entryClosed(entry))
}

func entryClosed(e *pooledGuard) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closed
}

func TestGuardProxyPoolConcurrentAcquireRelease(t *testing.T) {
	g := guard{egress: &merger.EgressPolicy{DenyPrivate: false, DenyMetadata: false}}
	key := guardKey(g)

	// Warm the pool with one holder so every goroutine takes the pooled
	// path (not the LoadOrStore race).
	u0, r0, err := guardProxyURL(g, "")
	require.NoError(t, err)

	const n = 32
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u, rel, err := guardProxyURL(g, "")
			require.NoError(t, err)
			require.Equal(t, u0, u)
			rel()
		}()
	}
	wg.Wait()
	r0()

	v, ok := guardProxies.Load(key)
	require.True(t, ok)
	entry := v.(*pooledGuard)
	entry.mu.Lock()
	refs := entry.refs
	entry.mu.Unlock()
	require.Zero(t, refs, "all holders released")

	entry.reap(key)
	_, ok = guardProxies.Load(key)
	require.False(t, ok)
}
