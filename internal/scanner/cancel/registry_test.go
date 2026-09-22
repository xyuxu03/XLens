package cancel

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestLateRegistrationSelfCancels: a job registering after CancelScan fired
// (the lease→register race) must interrupt itself immediately — otherwise the
// pause/cancel would strand the job on its lease.
func TestLateRegistrationSelfCancels(t *testing.T) {
	r := New()
	r.CancelScan("scan-1")

	ctx, cancel := context.WithCancel(context.Background())
	unregister := r.Add("scan-1", "job-1", cancel)
	select {
	case <-ctx.Done():
	default:
		t.Fatal("late registration must self-cancel")
	}
	unregister()
}

// TestTombstoneClearedAfterLastUnregister: once every interrupted job
// unregistered, a fresh cycle (resume) can register normally.
func TestTombstoneClearedAfterLastUnregister(t *testing.T) {
	r := New()
	ctx1, cancel1 := context.WithCancel(context.Background())
	u1 := r.Add("scan-1", "job-1", cancel1)
	r.CancelScan("scan-1")
	<-ctx1.Done()
	u1()

	ctx2, cancel2 := context.WithCancel(context.Background())
	u2 := r.Add("scan-1", "job-2", cancel2)
	select {
	case <-ctx2.Done():
		t.Fatal("registration after the interrupted cycle cleared must NOT self-cancel")
	case <-time.After(50 * time.Millisecond):
	}
	u2()
}

// TestConcurrentAddAndCancel hammers Add against CancelScan: every registered
// ctx must end up canceled (either by the wave or by its own late check).
func TestConcurrentAddAndCancel(t *testing.T) {
	r := New()
	const n = 64
	var wg sync.WaitGroup
	ctxs := make([]context.Context, n)
	cancels := make([]context.CancelFunc, n)
	for i := 0; i < n; i++ {
		ctxs[i], cancels[i] = context.WithCancel(context.Background())
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			r.Add("scan-1", "job-1", cancels[i])
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			r.CancelScan("scan-1")
		}
	}()
	wg.Wait()
	for _, ctx := range ctxs {
		select {
		case <-ctx.Done():
		default:
			t.Error("a context escaped both the cancel wave and the tombstone")
		}
	}
}
