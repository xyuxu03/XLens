package dnsx

import (
	"context"
	"errors"
	"testing"
	"time"

	dnsxlib "github.com/projectdiscovery/dnsx/libs/dnsx"
	"github.com/projectdiscovery/retryabledns"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

func failureTestAdapter(t *testing.T, data *retryabledns.DNSData, queryErr error) *Adapter {
	t.Helper()
	ad, err := New(Config{Timeout: time.Second, Concurrency: 1}, nil)
	require.NoError(t, err)
	ad.queryMultiple = func(*dnsxlib.DNSX, string) (*retryabledns.DNSData, error) {
		return data, queryErr
	}
	return ad
}

func TestResolvePropagatesEmitError(t *testing.T) {
	sentinel := errors.New("output unavailable")
	ad := failureTestAdapter(t, &retryabledns.DNSData{A: []string{"192.0.2.1"}}, nil)
	err := ad.Resolve(context.Background(), capability.ResolveQuery{Names: []string{"one.example"}}, func(capability.ResolveResult) error {
		return sentinel
	})
	require.ErrorIs(t, err, sentinel)
}

func TestResolveDistinguishesNXDOMAINFromResolverFailure(t *testing.T) {
	ad := failureTestAdapter(t, &retryabledns.DNSData{StatusCode: "NXDOMAIN"}, nil)
	called := false
	require.NoError(t, ad.Resolve(context.Background(), capability.ResolveQuery{Names: []string{"missing.example"}}, func(capability.ResolveResult) error {
		called = true
		return nil
	}))
	require.False(t, called)

	resolverErr := errors.New("SERVFAIL")
	ad = failureTestAdapter(t, nil, resolverErr)
	err := ad.Resolve(context.Background(), capability.ResolveQuery{Names: []string{"broken.example"}}, func(capability.ResolveResult) error { return nil })
	require.ErrorIs(t, err, resolverErr)
}

func TestAcceleratedResolvePropagatesEmitErrorAndCancellation(t *testing.T) {
	ad := failureTestAdapter(t, &retryabledns.DNSData{A: []string{"192.0.2.1"}}, nil)
	ad.WithAccelerator(&recordingAcc{hits: map[string][]string{"one.example": {"192.0.2.1"}}}, 1)
	sentinel := errors.New("write failed")
	err := ad.Resolve(context.Background(), capability.ResolveQuery{Names: []string{"one.example"}}, func(capability.ResolveResult) error { return sentinel })
	require.ErrorIs(t, err, sentinel)

	ctx, cancel := context.WithCancel(context.Background())
	err = ad.Resolve(ctx, capability.ResolveQuery{Names: []string{"one.example"}}, func(capability.ResolveResult) error {
		cancel()
		return nil
	})
	require.ErrorIs(t, err, context.Canceled)
}
