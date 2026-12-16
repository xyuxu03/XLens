package queue

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func expectNoWake(t *testing.T, ch <-chan struct{}, within time.Duration) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("unexpected wake signal")
	case <-time.After(within):
	}
}

func TestWakeWakesBoundedWaitersPerCapability(t *testing.T) {
	q := New(nil)
	a, cancelA := q.Watch("resolve")
	defer cancelA()
	b, cancelB := q.Watch("resolve")
	defer cancelB()
	c, cancelC := q.Watch("resolve")
	defer cancelC()
	other, cancelOther := q.Watch("http_probe")
	defer cancelOther()

	q.WakeN("resolve", 2)
	woken := 0
	for _, ch := range []<-chan struct{}{a, b, c} {
		select {
		case <-ch:
			woken++
		case <-time.After(30 * time.Millisecond):
		}
	}
	require.Equal(t, 2, woken, "WakeN must wake exactly two idle waiters")
	expectNoWake(t, other, 20*time.Millisecond)

	// One job wake must never broadcast to every slot.
	q.Wake("resolve")
	remaining := 0
	for _, ch := range []<-chan struct{}{a, b, c} {
		select {
		case <-ch:
			remaining++
		case <-time.After(30 * time.Millisecond):
		}
	}
	require.Equal(t, 1, remaining, "Wake must wake one additional waiter")
	expectNoWake(t, other, 20*time.Millisecond)
}

func TestWatchCancelStopsFutureWakes(t *testing.T) {
	q := New(nil)
	ch, cancel := q.Watch("resolve")
	cancel()
	q.Wake("resolve")
	expectNoWake(t, ch, 20*time.Millisecond)
}
