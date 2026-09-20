package rate

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAcquireUnlimited(t *testing.T) {
	c := New(Config{})
	defer c.Close()
	require.False(t, c.Enabled())
	for i := 0; i < 1000; i++ {
		require.NoError(t, c.Acquire(context.Background(), ClassQPS, Dimensions{ScanID: "s", Group: "g", Host: "h"}))
	}
	require.Equal(t, 0, c.Buckets())
}

func TestHostRateSeparateBuckets(t *testing.T) {
	c := New(Config{PerHost: map[Class]Rate{ClassQPS: {PerSecond: 1}}})
	defer c.Close()
	d := Dimensions{ScanID: "s"}
	// host a: first token free, host b: independent bucket also free.
	require.NoError(t, c.Acquire(context.Background(), ClassQPS, Dimensions{ScanID: d.ScanID, Host: "a"}))
	require.NoError(t, c.Acquire(context.Background(), ClassQPS, Dimensions{ScanID: d.ScanID, Host: "b"}))
	require.Equal(t, 2, c.Buckets())
}

func TestHostRateBlocksWhenExhausted(t *testing.T) {
	c := New(Config{PerHost: map[Class]Rate{ClassQPS: {PerSecond: 1}}})
	defer c.Close()
	d := Dimensions{Host: "a"}
	require.NoError(t, c.Acquire(context.Background(), ClassQPS, d))
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	err := c.Acquire(ctx, ClassQPS, d)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestGlobalAndClassIsolated(t *testing.T) {
	c := New(Config{
		Global:  map[Class]Rate{ClassQPS: {PerSecond: 2}},
		PerScan: map[Class]Rate{ClassPPS: {PerSecond: 2}},
	})
	defer c.Close()
	require.True(t, c.Enabled())
	require.NoError(t, c.Acquire(context.Background(), ClassQPS, Dimensions{ScanID: "s1"}))
	require.NoError(t, c.Acquire(context.Background(), ClassQPS, Dimensions{ScanID: "s2"}))
	// QPS global exhausted, PPS untouched.
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	require.Error(t, c.Acquire(ctx, ClassQPS, Dimensions{ScanID: "s3"}))
	require.NoError(t, c.Acquire(context.Background(), ClassPPS, Dimensions{ScanID: "s1"}))
}

func TestForgetScanAndSweep(t *testing.T) {
	c := New(Config{PerScan: map[Class]Rate{ClassQPS: {PerSecond: 10}}, PerHost: map[Class]Rate{ClassQPS: {PerSecond: 10}}})
	defer c.Close()
	require.NoError(t, c.Acquire(context.Background(), ClassQPS, Dimensions{ScanID: "s1", Host: "h1"}))
	require.NoError(t, c.Acquire(context.Background(), ClassQPS, Dimensions{ScanID: "s2", Host: "h2"}))
	// Buckets: scan|qps|s1, host|qps|h1, scan|qps|s2, host|qps|h2.
	require.Equal(t, 4, c.Buckets())

	// ForgetScan drops scan-scoped buckets only; group/host buckets are
	// platform-shared and expire via Sweep TTL.
	c.ForgetScan("s1")
	require.Equal(t, 3, c.Buckets())

	c.now = func() time.Time { return time.Now().Add(time.Hour) }
	require.Equal(t, 3, c.Sweep(DefaultIdleTTL))
	require.Equal(t, 0, c.Buckets())
}
