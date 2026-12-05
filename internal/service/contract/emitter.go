// Per-job buffered finding emitter (micro-batching for the emit path).
//
// Executors keep their model.EmitFunc shape; the difference is that findings
// accumulate in a per-job buffer and are flushed in windows of 256 findings
// or 1 second (whichever first), plus a forced flush before the worker's
// Complete/Fail transition (see internal/scanner/worker). One flush is one
// consolidation + one transactional batch write, instead of ~2 databases
// transactions per finding.
package contract

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// Emit flush tuning: trigger sizes for the per-job finding buffer. A batch
// of 256 keeps a worst-case flush in the sub-second range on PostgreSQL while
// amortizing per-finding transaction overhead over ~3 orders of magnitude;
// the 1s window bounds how long freshly discovered findings wait before they
// are visible to the UI/notification feed while a slow trickle of findings
// runs.
const (
	EmitBatchSize     = 256
	EmitFlushInterval = time.Second
	// EmitFlushTimeout bounds the flush window on the emitter side, for the
	// timer-triggered flush (the worker's terminal flush bounds itself with
	// the same value, worker.emitFlushTimeout). The two constants must stay
	// aligned: a hung store may delay, but never stall past it.
	EmitFlushTimeout = 30 * time.Second
)

// errEmitterSealed reports Emit calls after the worker sealed the emitter for
// its terminal flush: straggling executor goroutines must observe an explicit
// error instead of buffering findings that no flush would ever cover.
var errEmitterSealed = errors.New("emit: job emitter sealed for terminal flush")

// errEmitterDiscarded reports Emit/Flush calls on an emitter whose job
// invocation already reached its terminal state. Straggling executor
// goroutines must observe an error instead of silently buffering findings
// that would never be flushed.
var errEmitterDiscarded = errors.New("emit: job emitter already discarded")

// bufferedEmitter is the per-job finding buffer. Concurrency: executors may
// Emit from several goroutines; the worker Flushes once at the end; a
// time.AfterFunc callback Flushes the current window. emit ordering is
// guaranteed by never holding two flushes at once (flushMu) and by stealing
// the buffer under mu.
//
// Terminal-sealing: Seal rejects further Emit calls and parks the buffer for
// the one terminal Flush that follows; Seal→Flush covers exactly the accepted
// set, so nothing acknowledged before Complete/Fail can be lost to the
// post-terminal Discard.
type bufferedEmitter struct {
	sink   func(ctx context.Context, batch []asset.Finding) error
	tctx   context.Context // timer-flush base context (pool ctx)
	batchN int
	every  time.Duration

	flushMu sync.Mutex // serializes flush writes: batch order == emit order

	mu        sync.Mutex // guards buffer, timer, failed, sealed, discarded
	buffer    []asset.Finding
	timer     *time.Timer
	failed    error
	sealed    bool
	discarded bool
}

// newBufferedEmitter builds the buffer around a flush sink. Non-positive cfg
// values fall back to the package defaults (EmitBatchSize/EmitFlushInterval).
func newBufferedEmitter(sink func(context.Context, []asset.Finding) error, timerCtx context.Context, batchN int, every time.Duration) *bufferedEmitter {
	if sink == nil {
		panic("contract: nil emit flush sink")
	}
	if timerCtx == nil {
		timerCtx = context.Background()
	}
	if batchN <= 0 {
		batchN = EmitBatchSize
	}
	if every <= 0 {
		every = EmitFlushInterval
	}
	return &bufferedEmitter{
		sink:   sink,
		tctx:   timerCtx,
		batchN: batchN,
		every:  every,
		buffer: make([]asset.Finding, 0, batchN),
	}
}

// Emit buffers one finding. When the buffer reaches the batch size the
// current goroutine flushes synchronously; the caller's ctx bounds that
// write. The 1-second window is armed lazily per batch (no idle ticker
// goroutine exists while nothing is buffered). Once the worker sealed the
// emitter for its terminal flush, Emit rejects the finding with
// errEmitterSealed — a straggling executor goroutine must never buffer into
// a window no flush would cover.
func (e *bufferedEmitter) Emit(ctx context.Context, f asset.Finding) error {
	e.mu.Lock()
	if e.discarded {
		e.mu.Unlock()
		return errEmitterDiscarded
	}
	if e.sealed {
		e.mu.Unlock()
		return errEmitterSealed
	}
	if e.failed != nil {
		err := e.failed
		e.mu.Unlock()
		return err
	}
	e.buffer = append(e.buffer, f)
	n := len(e.buffer)
	if e.timer == nil {
		e.timer = time.AfterFunc(e.every, e.autoFlush)
	}
	e.mu.Unlock()
	if n >= e.batchN {
		return e.Flush(ctx)
	}
	return nil
}

// Seal closes the emitter for further Emit calls and parks the pending
// buffer for the ONE terminal Flush that follows (the worker calls it
// before Complete/Fail). Sealing without a following Flush would strand the
// buffer, so Seal keeps it and stops the flush timer — after Seal, only the
// terminal Flush (or a legacy Discard) touches the state. Safe to call
// concurrently with Emit/Flush; nothing accepted before the seal is lost.
func (e *bufferedEmitter) Seal() {
	e.mu.Lock()
	e.sealed = true
	e.stopTimerLocked()
	e.mu.Unlock()
}

// Flush persists the buffered findings now. Concurrent Flushes serialize: the
// second one waits and then flushes whatever was buffered in the meantime (or
// no-ops on an empty buffer). On a write failure the batch is dropped and the
// failure becomes sticky — later Emit/Flush calls report it, the worker fails
// the job instead of acknowledging it complete, and the requeued attempt
// re-emits the findings.
func (e *bufferedEmitter) Flush(ctx context.Context) error {
	e.flushMu.Lock()
	defer e.flushMu.Unlock()
	e.mu.Lock()
	if e.discarded {
		e.mu.Unlock()
		return errEmitterDiscarded
	}
	if e.failed != nil {
		err := e.failed
		e.buffer = nil // drop the buffer: the failed wall is sticky
		e.stopTimerLocked()
		e.mu.Unlock()
		return err
	}
	if len(e.buffer) == 0 {
		e.mu.Unlock()
		return nil
	}
	batch := e.buffer
	// Hand the sink its own backing array: new findings (early findings of
	// the next window) must never overwrite rows the sink is still writing.
	e.buffer = make([]asset.Finding, 0, e.batchN)
	e.stopTimerLocked()
	e.mu.Unlock()
	if err := e.sink(ctx, batch); err != nil {
		e.mu.Lock()
		if e.failed == nil {
			e.failed = err
		}
		e.mu.Unlock()
		return err
	}
	return nil
}

// Discard closes the emitter after the job's terminal transition: pending
// buffers are dropped (the job has already been failed/completed with fully
// flushed state), the timer is stopped, and late Emit calls return
// errEmitterDiscarded.
func (e *bufferedEmitter) Discard() {
	e.mu.Lock()
	e.discarded = true
	e.stopTimerLocked()
	e.buffer = nil // release the leftover window (if any) eagerly
	e.mu.Unlock()
}

// autoFlush is the AfterFunc callback of the current window. It stops the
// window timer and flushes under the pool-scoped base context: a cancelled
// pool context surfaces as a flush failure, which the worker's final Flush
// observes and turns into a requeued job (findings are never left behind
// silently).
func (e *bufferedEmitter) autoFlush() {
	e.mu.Lock()
	e.timer = nil
	// After Seal (or Discard) the terminal flow owns the last write
	// attempt; a timer callback racing the seal simply stands down.
	if e.discarded || e.sealed {
		e.mu.Unlock()
		return
	}
	pending := len(e.buffer) > 0 && e.failed == nil
	e.mu.Unlock()
	if !pending {
		return
	}
	// The timer flush follows the SAME cancellation rules as the worker's
	// terminal flush: a cancelled pool/job context must not have the caller
	// cancel the write — a shutdown-cancelled base ctx otherwise manufactures
	// an unrecoverable sticky failure and the worker's (detached) final Flush
	// would drop an intact buffer. Transient DB errors still become sticky
	// failures and requeue the job; only cancellation is neutralized.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(e.tctx), EmitFlushTimeout)
	defer cancel()
	_ = e.Flush(fctx) // failures become sticky; the worker's flush reports them
}

func (e *bufferedEmitter) stopTimerLocked() {
	if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
}
