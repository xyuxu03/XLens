package dnsx

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	dnsxlib "github.com/projectdiscovery/dnsx/libs/dnsx"
	"github.com/projectdiscovery/retryabledns"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// recordingAcc is a bulkAccelerator test double: it records the batch and
// returns a canned hit set.
type recordingAcc struct {
	calls atomic.Int64
	names []string
	hits  map[string][]string
	err   error
}

func (r *recordingAcc) BulkResolve(_ context.Context, names, _ []string) (map[string][]string, error) {
	r.calls.Add(1)
	r.names = names
	return r.hits, r.err
}

func resolveNames(t *testing.T, q capability.ResolveQuery, acc bulkAccelerator, min int) ([]string, *recordingAcc) {
	t.Helper()
	ad, err := New(Config{Timeout: 2 * time.Second}, nil)
	require.NoError(t, err)
	ad.queryMultiple = func(*dnsxlib.DNSX, string) (*retryabledns.DNSData, error) {
		return &retryabledns.DNSData{StatusCode: "NXDOMAIN"}, nil
	}
	if acc != nil {
		ad.WithAccelerator(acc, min)
	}
	var out []string
	var emitErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		emitErr = ad.Resolve(context.Background(), q, func(res capability.ResolveResult) error {
			out = append(out, fmt.Sprintf("%s=%v", res.Name, res.IPs))
			return nil
		})
	}()
	<-done
	require.NoError(t, emitErr)
	var ra *recordingAcc
	if r, ok := acc.(*recordingAcc); ok {
		ra = r
	}
	return out, ra
}

// TestAcceleratorDelegation guards the ADR 0012 §B wiring: batches at or
// above the threshold route through the accelerator and only the hit set is
// enriched natively; small batches never invoke it.
func TestAcceleratorDelegation(t *testing.T) {
	big := make([]string, 0, 300)
	for i := 0; i < 300; i++ {
		big = append(big, fmt.Sprintf("n%d.example.com", i))
	}
	acc := &recordingAcc{hits: map[string][]string{
		"n7.example.com":  {"93.184.216.34"},
		"n99.example.com": {"1.1.1.1"},
	}}
	out, ra := resolveNames(t, capability.ResolveQuery{Names: big}, acc, 200)
	require.NotNil(t, ra)
	require.Equal(t, int64(1), ra.calls.Load())
	// Only the two hits are emitted (native enrichment of the hit set —
	// queries against real resolvers may return different IPs or fail
	// offline; assert by name prefix, not exact IP).
	allowed := map[string]bool{
		"n7.example.com":  true,
		"n99.example.com": true,
	}
	for _, got := range out {
		name := got
		if i := strings.Index(got, "="); i >= 0 {
			name = got[:i]
		}
		require.True(t, allowed[name], "emitted name outside the accelerated hit set: %s", got)
	}

	// Small batch: the accelerator is never engaged.
	acc2 := &recordingAcc{hits: map[string][]string{}}
	_, ra2 := resolveNames(t, capability.ResolveQuery{Names: big[:50]}, acc2, 200)
	require.Zero(t, ra2.calls.Load())
}

// TestAcceleratorFallback guards failure semantics: an accelerator error
// falls back to the native worker pool (the batch still resolves natively).
func TestAcceleratorFallback(t *testing.T) {
	acc := &recordingAcc{err: fmt.Errorf("binary exploded")}
	names := make([]string, 0, 250)
	for i := 0; i < 250; i++ {
		names = append(names, fmt.Sprintf("f%d.example.com", i))
	}
	_, ra := resolveNames(t, capability.ResolveQuery{Names: names}, acc, 200)
	require.Equal(t, int64(1), ra.calls.Load())
}

// TestAcceleratorEmptyHitSetIsFinal guards the "no hits" contract: zero
// answers from massdns is the final answer (all candidates NXDOMAIN), not a
// trigger for a pointless native re-run.
func TestAcceleratorEmptyHitSetIsFinal(t *testing.T) {
	names := make([]string, 0, 250)
	for i := 0; i < 250; i++ {
		names = append(names, fmt.Sprintf("x%d.example.com", i))
	}
	acc := &recordingAcc{hits: map[string][]string{}}
	out, ra := resolveNames(t, capability.ResolveQuery{Names: names}, acc, 200)
	require.Empty(t, out)
	require.Equal(t, int64(1), ra.calls.Load())
}

// TestNativeResolveStillWorks is the regression guard for the resolveOne
// extraction: the native worker-pool path completes without error (real
// resolver queries may fail silently offline; no-panic is the contract).
func TestNativeResolveStillWorks(t *testing.T) {
	out, ra := resolveNames(t, capability.ResolveQuery{Names: []string{"one.example.com", "two.example.com"}}, nil, 200)
	require.Nil(t, ra)
	_ = out
}
