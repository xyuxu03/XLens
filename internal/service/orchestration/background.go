package orchestration

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// Background owns every long-lived goroutine started by the runtime. Cancellation
// and waiting happen before storage is closed, preventing late DB writes.
type Background struct {
	ctx    context.Context
	cancel context.CancelFunc
	log    *slog.Logger

	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
	done   chan struct{}
	wait   sync.Once
	active atomic.Int64
}

func NewBackground(parent context.Context, log *slog.Logger) *Background {
	if parent == nil {
		parent = context.Background()
	}
	if log == nil {
		log = slog.Default()
	}
	ctx, cancel := context.WithCancel(parent)
	return &Background{ctx: ctx, cancel: cancel, log: log, done: make(chan struct{})}
}

func (b *Background) Context() context.Context { return b.ctx }

// Go starts fn under the runtime root context. It returns false after shutdown
// begins, which lets completion hooks avoid accepting new work during drain.
func (b *Background) Go(name string, fn func(context.Context)) bool {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return false
	}
	b.wg.Add(1)
	b.active.Add(1)
	b.mu.Unlock()
	go func() {
		defer b.wg.Done()
		defer b.active.Add(-1)
		defer func() {
			if recovered := recover(); recovered != nil {
				b.log.Error("background task panic", "task", name, "panic", recovered, "stack", string(debug.Stack()))
			}
		}()
		fn(b.ctx)
	}()
	return true
}

// Shutdown rejects new tasks, cancels the root, and waits for all goroutines.
func (b *Background) Shutdown(timeout time.Duration) error {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		b.cancel()
	}
	b.mu.Unlock()
	b.wait.Do(func() {
		go func() {
			b.wg.Wait()
			close(b.done)
		}()
	})
	if timeout <= 0 {
		<-b.done
		return nil
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-b.done:
		return nil
	case <-timer.C:
		return fmt.Errorf("%d background tasks did not stop within %s", b.active.Load(), timeout)
	}
}
