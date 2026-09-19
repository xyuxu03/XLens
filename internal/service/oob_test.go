package service_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/testenv"
)

type fakeOOBSession struct {
	url    string
	ch     chan capability.OOBInteraction
	closed atomic.Bool
}

func (f *fakeOOBSession) URL() string { return f.url }

func (f *fakeOOBSession) Interactions() <-chan capability.OOBInteraction { return f.ch }

func (f *fakeOOBSession) Close() error {
	if f.closed.CompareAndSwap(false, true) {
		close(f.ch)
	}
	return nil
}

type fakeOOBDetector struct {
	sessions []*fakeOOBSession
}

func (f *fakeOOBDetector) NewSession(_ context.Context) (capability.OOBSession, error) {
	s := &fakeOOBSession{url: "abc123.oast.example.com", ch: make(chan capability.OOBInteraction, 8)}
	f.sessions = append(f.sessions, s)
	return s, nil
}

func TestOOBNotConfigured(t *testing.T) {
	svc, _, _ := testenv.New(t)
	require.False(t, svc.OOBEnabled())
	_, err := svc.CreateOOBSession(context.Background())
	require.ErrorIs(t, err, service.ErrUnavailable)
}

func TestOOBSessionLifecycle(t *testing.T) {
	svc, _, _ := testenv.New(t)
	detector := &fakeOOBDetector{}
	svc.SetOOB(detector, time.Hour)
	require.True(t, svc.OOBEnabled())

	info, err := svc.CreateOOBSession(context.Background())
	require.NoError(t, err)
	require.Equal(t, "abc123.oast.example.com", info.URL)
	require.Len(t, detector.sessions, 1)

	detector.sessions[0].ch <- capability.OOBInteraction{
		Protocol: "dns", UniqueID: "abc123", RemoteAddress: "1.2.3.4:53",
	}

	got, interactions, err := svc.GetOOBSession(context.Background(), info.ID)
	require.NoError(t, err)
	require.Equal(t, info.URL, got.URL)
	require.Len(t, interactions, 1)
	require.Equal(t, "dns", interactions[0].Protocol)

	_, interactions, err = svc.GetOOBSession(context.Background(), info.ID)
	require.NoError(t, err)
	require.Empty(t, interactions, "drained")

	require.NoError(t, svc.CloseOOBSession(context.Background(), info.ID))
	require.True(t, detector.sessions[0].closed.Load())
	_, _, err = svc.GetOOBSession(context.Background(), info.ID)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestOOBSessionTTLExpiry(t *testing.T) {
	svc, _, _ := testenv.New(t)
	detector := &fakeOOBDetector{}
	svc.SetOOB(detector, 50*time.Millisecond)

	info, err := svc.CreateOOBSession(context.Background())
	require.NoError(t, err)

	time.Sleep(80 * time.Millisecond)
	_, _, err = svc.GetOOBSession(context.Background(), info.ID)
	require.ErrorIs(t, err, service.ErrNotFound)
	require.Eventually(t, func() bool { return detector.sessions[0].closed.Load() }, 2*time.Second, 20*time.Millisecond,
		"expired session must be closed")
}
