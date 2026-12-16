// Package worker runs the worker pool: per-capability workers lease jobs from
// the queue, heartbeat the lease while executing and complete/fail the job.
// Cancellation of a paused/cancelled scan propagates to the job context; an
// interrupted job is failed with retry so it is requeued (pause_graceful).
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/model"

	scanexec "github.com/xyuxu/xlens/internal/scanner/exec"
)

// EmitFactory builds a job-scoped emit func (a Finding Merger bound to the
// job's project/scan/stage). Returning an error fails the job without retry.
// ctx is the worker's lease-scoped context: the factory must use it for its
// reads so a cancelled scan stops leasing work instead of finishing the
// lookup on a detached context.
//
// The factory may additionally build a BUFFERED emit func (findings are
// flushed in batches). Buffered emitters must register a flush handle on the
// factory ctx via EmitFlushRegistration so the worker can force a flush
// before every terminal transition: Complete must never acknowledge a job
// whose findings are still in memory, and a failed/interrupted attempt must
// keep its partial results. Factories that do not register flush as before:
// every emit call is already durable, nothing to flush.
type EmitFactory func(ctx context.Context, job *model.Job) (model.EmitFunc, error)

// EmitFlusher is the durable-flush surface a buffered emit func registers
// with the worker (see EmitFlushRegistration).
type EmitFlusher interface {
	// Flush durably persists every finding buffered so far. An error fails
	// the job: the attempt never pretends to be complete with findings
	// still in memory. Flush must be safe to call concurrently with Emit
	// and with itself; a flush that finds an empty buffer is a no-op.
	Flush(ctx context.Context) error
	// Discard drops any late buffer after the job has reached its terminal
	// state and stops the flush timer. Emit calls arriving after Discard
	// must be rejected (straggling executor goroutines), never silently
	// buffered.
	Discard()
}

// EmitSealer is the optional terminal-sealing surface of a job emitter.
// The worker seals before the final Flush when the emitter implements it:
// every finding the executor got acknowledged BEFORE the seal is guaranteed
// to be inside that Flush, and Emit calls arriving after it fail with an
// explicit error instead of being buffered into the post-terminal Discard.
// Emitters without Seal keep the legacy window (their findings accepted
// after the final Flush are dropped with Discard) — the interface is
// additive and backwards compatible.
type EmitSealer interface {
	// Seal rejects all further Emit calls and stops the flush timer while
	// keeping the buffered findings for the terminal Flush that follows.
	// It must be safe to call concurrently with Emit/Flush.
	Seal()
}

// emitFlushKey is the ctx key carrying the per-job registration function.
// It is scoped to one runJob invocation: the registration function closes
// over that invocation's flusher variable, so concurrent attempts of the
// same job (lease loss/reclaim) never see each other's emitter.
type emitFlushKey struct{}

// WithEmitFlushRegistration wraps ctx so an EmitFactory invoked with it can
// register its buffered emitter on *target (which runJob owns). Exported for
// tests/tools that invoke emit factories outside a worker pool.
func WithEmitFlushRegistration(ctx context.Context, target *EmitFlusher) context.Context {
	return context.WithValue(ctx, emitFlushKey{}, func(f EmitFlusher) { *target = f })
}

// EmitFlushRegistration returns the per-job emitter registration function
// carried by the factory ctx. ok is false for factories invoked outside a
// worker pool (tests, tools) or when the factory did not wrap the ctx.
// Registering is optional: plain emit funcs keep synchronous semantics.
func EmitFlushRegistration(ctx context.Context) (register func(EmitFlusher), ok bool) {
	register, ok = ctx.Value(emitFlushKey{}).(func(EmitFlusher))
	return register, ok
}

// JobQueue is the lease lifecycle surface the pool needs. *queue.Queue
// implements it; tests can substitute a deterministic fake without a
// database.
type JobQueue interface {
	Lease(ctx context.Context, capability, owner string) (*model.Job, error)
	MarkRunning(ctx context.Context, jobID, owner, leaseToken string) error
	Heartbeat(ctx context.Context, jobID, owner, leaseToken string) error
	Complete(ctx context.Context, jobID, owner, leaseToken string) error
	Fail(ctx context.Context, jobID, owner, leaseToken, errMsg string, retry bool) error
}

// WorkSignals is the optional wait/notify surface of a queue. *queue.Queue
// implements it: idle workers block on Watch instead of polling Lease, and a
// single fallback poller refreshes queued capabilities. Kept optional so fake
// queues in tests keep using the backoff timer.
type WorkSignals interface {
	Watch(capability string) (<-chan struct{}, func())
	Wake(capability string)
	QueuedCapabilities(ctx context.Context) ([]string, error)
}

// Slot-count limits and lifecycle errors for ResizeSlots.
const MaxSlotsPerCapability = 1024

var (
	ErrUnknownCapability = errors.New("worker: unknown capability")
	ErrInvalidSlots      = errors.New("worker: invalid slot count")
	ErrPoolRunning       = errors.New("worker: pool is already running")
	ErrPoolStopped       = errors.New("worker: pool is stopped")
)

// Config configures a Pool.
type Config struct {
	Owner           string
	Slots           map[string]int // capability -> concurrent workers (default 1)
	PollInterval    time.Duration  // initial idle backoff when no job is available
	MaxPollInterval time.Duration  // idle backoff ceiling
	// FallbackPollInterval is the single shared refresh cadence used when the
	// queue supports WorkSignals (covers transitions made outside the queue).
	FallbackPollInterval time.Duration
	LeaseTTL             time.Duration
	HeartbeatEvery       time.Duration
}

// Default idle/fallback intervals.
const (
	DefaultPollInterval         = 200 * time.Millisecond
	DefaultMaxPollInterval      = 1 * time.Second
	DefaultFallbackPollInterval = 5 * time.Second
)

// Pool is the worker plane (MVP runs in-process).
type Pool struct {
	q       JobQueue
	signals WorkSignals
	execs   map[string]model.Executor
	emit    EmitFactory
	cfg     Config
	log     *slog.Logger
	cancels *cancel.Registry

	mu       sync.Mutex
	cond     *sync.Cond
	started  bool
	finished bool
	closing  bool
	ctx      context.Context
	caps     map[string]*capState
	pending  map[string]int
	active   int
}

type capState struct {
	target int
	stops  []chan struct{}
}

// New builds a Pool.
func New(q JobQueue, execs map[string]model.Executor, emit EmitFactory, cfg Config, log *slog.Logger) *Pool {
	if log == nil {
		log = slog.Default()
	}
	if cfg.Owner == "" {
		cfg.Owner = "worker"
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = DefaultPollInterval
	}
	if cfg.MaxPollInterval <= 0 {
		cfg.MaxPollInterval = cfg.PollInterval * 5
		if cfg.MaxPollInterval > DefaultMaxPollInterval {
			cfg.MaxPollInterval = DefaultMaxPollInterval
		}
	}
	if cfg.MaxPollInterval < cfg.PollInterval {
		cfg.MaxPollInterval = cfg.PollInterval
	}
	if cfg.FallbackPollInterval <= 0 {
		cfg.FallbackPollInterval = DefaultFallbackPollInterval
	}
	if cfg.HeartbeatEvery <= 0 {
		cfg.HeartbeatEvery = cfg.LeaseTTL / 3
		if cfg.HeartbeatEvery <= 0 {
			cfg.HeartbeatEvery = 10 * time.Second
		}
	}
	p := &Pool{q: q, execs: execs, emit: emit, cfg: cfg, log: log, pending: map[string]int{}}
	if signals, ok := q.(WorkSignals); ok {
		p.signals = signals
	}
	p.cond = sync.NewCond(&p.mu)
	return p
}

// WithCancels injects the shared job-cancel registry so pause_graceful/cancel
// can interrupt in-flight jobs.
func (p *Pool) WithCancels(r *cancel.Registry) *Pool { p.cancels = r; return p }

// Run starts all workers and blocks until ctx is done and all workers finish.
// ResizeSlots may be called concurrently after Run has started; growth adds
// workers immediately and shrink asks excess workers to exit after their
// current job. A zero slot count is valid (the capability is idle).
func (p *Pool) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// Validate configured slots before starting anything. An unknown capability
	// in Config.Slots is a wiring bug, not something to silently ignore.
	for capName, n := range p.cfg.Slots {
		if _, ok := p.execs[capName]; !ok {
			return fmt.Errorf("%w: %q", ErrUnknownCapability, capName)
		}
		if n < 0 || n > MaxSlotsPerCapability {
			return fmt.Errorf("%w: %d (want 0..%d)", ErrInvalidSlots, n, MaxSlotsPerCapability)
		}
	}
	p.mu.Lock()
	if p.started && !p.finished {
		p.mu.Unlock()
		return ErrPoolRunning
	}
	if p.finished {
		p.mu.Unlock()
		return ErrPoolStopped
	}
	p.started = true
	p.ctx = ctx
	p.caps = make(map[string]*capState, len(p.execs))
	for capName := range p.execs {
		n, ok := p.pending[capName]
		if !ok {
			n, ok = p.cfg.Slots[capName]
			if !ok {
				n = 1 // missing capability config defaults to one worker
			}
		}
		p.setTargetLocked(capName, n)
	}
	p.pending = nil
	p.mu.Unlock()

	pollerDone := make(chan struct{})
	if p.signals != nil {
		go func() {
			defer close(pollerDone)
			p.pollFallback(ctx)
		}()
	} else {
		close(pollerDone)
	}

	<-ctx.Done()

	p.mu.Lock()
	// No Add/spawn may happen after this point; all stop channels are closed
	// exactly once and Run waits for active workers through the condition
	// variable (never a WaitGroup Add/Wait race).
	p.closing = true
	for _, cs := range p.caps {
		for _, stop := range cs.stops {
			close(stop)
		}
		cs.stops = nil
		cs.target = 0
	}
	for p.active > 0 {
		p.cond.Wait()
	}
	p.finished = true
	p.mu.Unlock()
	<-pollerDone
	return nil
}

// ResizeSlots changes the target number of workers for capability. Negative
// values and unknown capabilities are rejected. Before Run, the value is
// remembered as the initial target. Shrinking never cancels an in-flight job:
// excess workers observe the stop channel only after runJob returns.
func (p *Pool) ResizeSlots(capability string, n int) error {
	if n < 0 || n > MaxSlotsPerCapability {
		return fmt.Errorf("%w: %d (want 0..%d)", ErrInvalidSlots, n, MaxSlotsPerCapability)
	}
	if _, ok := p.execs[capability]; !ok {
		return fmt.Errorf("%w: %q", ErrUnknownCapability, capability)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.started {
		p.pending[capability] = n
		return nil
	}
	if p.closing || p.finished {
		return ErrPoolStopped
	}
	p.setTargetLocked(capability, n)
	return nil
}

func (p *Pool) setTargetLocked(capName string, n int) {
	cs := p.caps[capName]
	if cs == nil {
		cs = &capState{}
		p.caps[capName] = cs
	}
	for len(cs.stops) < n {
		stop := make(chan struct{})
		cs.stops = append(cs.stops, stop)
		p.active++
		go p.loop(p.ctx, capName, stop)
	}
	for len(cs.stops) > n {
		idx := len(cs.stops) - 1
		close(cs.stops[idx])
		cs.stops = cs.stops[:idx]
	}
	cs.target = n
}

// TargetSlots reports the current target worker count for capability. It is
// useful for runtime settings/health surfaces and for tests.
func (p *Pool) TargetSlots(capability string) (int, error) {
	if _, ok := p.execs[capability]; !ok {
		return 0, fmt.Errorf("%w: %q", ErrUnknownCapability, capability)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.started {
		if n, ok := p.pending[capability]; ok {
			return n, nil
		}
		if n, ok := p.cfg.Slots[capability]; ok {
			return n, nil
		}
		return 1, nil
	}
	if cs := p.caps[capability]; cs != nil {
		return cs.target, nil
	}
	return 0, nil
}

// Capabilities returns the registered executor capabilities.
func (p *Pool) Capabilities() []string {
	out := make([]string, 0, len(p.execs))
	for c := range p.execs {
		out = append(out, c)
	}
	return out
}

func (p *Pool) loop(ctx context.Context, capName string, stop <-chan struct{}) {
	defer p.workerDone()
	var backoff idleBackoff
	for {
		if stopped(ctx, stop) {
			return
		}
		// Register for wakeups BEFORE leasing: a job enqueued between an
		// empty Lease and the wait must not be missed.
		var watch <-chan struct{}
		var unwatch func()
		if p.signals != nil {
			watch, unwatch = p.signals.Watch(capName)
		}
		job, err := p.q.Lease(ctx, capName, p.cfg.Owner)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				if watch != nil {
					if !waitWake(ctx, stop, watch) {
						unwatch()
						return
					}
					unwatch()
					continue
				}
				if !sleepOrStop(ctx, stop, p.nextIdleDelay(&backoff)) {
					return
				}
				continue
			}
			if unwatch != nil {
				unwatch()
			}
			if ctx.Err() != nil || stopped(ctx, stop) {
				return
			}
			p.log.Warn("lease failed", "capability", capName, "err", err)
			if !sleepOrStop(ctx, stop, p.nextIdleDelay(&backoff)) {
				return
			}
			continue
		}
		if unwatch != nil {
			unwatch()
		}
		backoff.reset()
		// A stop request while a job is being leased must not abandon it:
		// run the current job, then the next loop observes stop.
		p.runJob(ctx, capName, job)
	}
}

// pollFallback periodically refreshes queued capabilities with ONE query for
// the whole pool. Idle workers block on Watch, so this is the only idle DB
// traffic; it covers transitions made outside the queue (e.g. scan resume or
// another process) without each worker slot polling on its own.
func (p *Pool) pollFallback(ctx context.Context) {
	t := time.NewTicker(p.cfg.FallbackPollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			caps, err := p.signals.QueuedCapabilities(ctx)
			if err != nil {
				if ctx.Err() == nil {
					p.log.Warn("queue capability refresh failed", "err", err)
				}
				continue
			}
			for _, capName := range caps {
				p.signals.Wake(capName)
			}
		}
	}
}

type idleBackoff struct {
	cur time.Duration
}

func (b *idleBackoff) reset() { b.cur = 0 }

// nextIdleDelay advances the exponential backoff (base PollInterval, ceiling
// MaxPollInterval) used when the queue has no WorkSignals support.
func (p *Pool) nextIdleDelay(b *idleBackoff) time.Duration {
	if b.cur < p.cfg.PollInterval {
		b.cur = p.cfg.PollInterval
	} else {
		b.cur *= 2
		if b.cur > p.cfg.MaxPollInterval {
			b.cur = p.cfg.MaxPollInterval
		}
	}
	return b.cur
}

func waitWake(ctx context.Context, stop <-chan struct{}, watch <-chan struct{}) bool {
	select {
	case <-ctx.Done():
		return false
	case <-stop:
		return false
	case <-watch:
		return true
	}
}

func (p *Pool) workerDone() {
	p.mu.Lock()
	p.active--
	if p.active == 0 {
		p.cond.Broadcast()
	}
	p.mu.Unlock()
}

func stopped(ctx context.Context, stop <-chan struct{}) bool {
	select {
	case <-ctx.Done():
		return true
	case <-stop:
		return true
	default:
		return false
	}
}

func (p *Pool) runJob(ctx context.Context, capName string, job *model.Job) {
	exec, ok := p.execs[capName]
	if !ok {
		_ = p.q.Fail(ctx, job.ID, p.cfg.Owner, job.LeaseToken, "no executor for capability", false)
		return
	}
	// Move leased → running now that we actually start executing: otherwise the
	// lease window shows as `leased=N, running=0` for the whole job lifetime,
	// which reads like a stalled stage.
	if err := p.q.MarkRunning(ctx, job.ID, p.cfg.Owner, job.LeaseToken); err != nil {
		// Lease lost (reaped / taken over): the reclaim path owns this job.
		p.log.Warn("mark running skipped (lease lost)", "job", job.ID, "capability", capName, "err", err)
		return
	}
	// Buffered emit funcs (per-job finding buffers) register themselves on
	// the factory ctx. runJob owns the registration target, so every job
	// invocation flushes exactly its own emitter even when two attempts of
	// the same job overlap after a lease loss.
	var emitter EmitFlusher
	emit, err := p.emit(WithEmitFlushRegistration(ctx, &emitter), job)
	if err != nil {
		_ = p.q.Fail(ctx, job.ID, p.cfg.Owner, job.LeaseToken, "emit factory: "+err.Error(), false)
		return
	}
	// A late Discard after the terminal transition neutralizes straggling
	// executor goroutines and releases the flush timer: no goroutine or
	// buffer outlives the job invocation.
	defer func() {
		if emitter != nil {
			emitter.Discard()
		}
	}()

	// The job context carries the execution deadline from the job's policy
	// snapshot (ADR 0008): a hung executor is bounded, not leased forever.
	var jobCtx context.Context
	var cancel context.CancelFunc
	if timeout := scanexec.JobTimeout(job); timeout > 0 {
		jobCtx, cancel = context.WithTimeout(ctx, timeout)
	} else {
		jobCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()
	if p.cancels != nil {
		defer p.cancels.Add(job.ScanID, job.ID, cancel)()
	}
	stop := p.heartbeat(jobCtx, job, cancel)
	defer close(stop)

	err = p.execJob(jobCtx, exec, job, emit)
	// Seal the emitter (when it supports it) BEFORE the final flush:
	// everything acknowledged before the seal is inside this Flush, and
	// straggling executor goroutines see an explicit error instead of
	// racing into the post-terminal Discard.
	// Seal the emitter (when it supports it) BEFORE the final flush:
	// everything acknowledged before the seal is inside this Flush, and
	// straggling executor goroutines see an explicit error instead of
	// racing into the post-terminal Discard.
	if sealer, ok := emitter.(EmitSealer); ok {
		sealer.Seal()
	}
	// Flush EVERY buffered finding before the job's terminal transition:
	// - Complete would otherwise acknowledge a job whose findings are still
	//   only in memory (fake completion), and
	// - fail/interrupt keeps partial results, which must include the
	//   buffered ones (pause_graceful resumption).
	// The flush context is detached AND bounded: pause/cancel/shutdown
	// cancel the job context first but must not prevent the final
	// persistence attempt, while a hung store cannot hold the lease
	// hostage forever either.
	if ferr := p.flushEmitter(ctx, emitter); err == nil {
		if ferr != nil {
			// The job must fail (and requeue) with the flush failure
			// attributable, never Complete with findings still in memory.
			err = fmt.Errorf("emit flush: %w", ferr)
		}
	} else if ferr != nil {
		// Keep the executor error (classification below) but do not hide
		// that the buffered findings were lost too.
		err = fmt.Errorf("%w; emit flush: %v", err, ferr)
	}
	if err != nil {
		if jobCtx.Err() != nil {
			// Interrupted by pause/cancel: requeue with partial results kept.
			_ = p.q.Fail(context.Background(), job.ID, p.cfg.Owner, job.LeaseToken, "interrupted: "+err.Error(), true)
			return
		}
		_ = p.q.Fail(context.Background(), job.ID, p.cfg.Owner, job.LeaseToken, err.Error(), true)
		return
	}
	if cerr := p.q.Complete(context.Background(), job.ID, p.cfg.Owner, job.LeaseToken); cerr != nil {
		if errors.Is(cerr, model.ErrLeaseLost) {
			p.log.Warn("lease lost before complete", "job", job.ID)
			return
		}
		p.log.Warn("complete failed", "job", job.ID, "err", cerr)
	}
}

// execJob runs the executor behind a recover boundary: a panicking engine
// (PD libraries are not panic-free) must fail this one job, never take the
// whole process down (audit P1-1).
func (p *Pool) execJob(ctx context.Context, exec model.Executor, job *model.Job, emit model.EmitFunc) (err error) {
	defer func() {
		if r := recover(); r != nil {
			p.log.Error("executor panic", "job", job.ID, "capability", job.Capability, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			err = fmt.Errorf("executor panic: %v", r)
		}
	}()
	return exec.Execute(ctx, job, emit)
}

// emitFlushTimeout bounds the final flush window. A worst-case batch is a
// few hundred multi-statement writes inside one PostgreSQL transaction;
// leaving margin for a busy database is cheaper than leaking a half-live
// lease on a stuck one. It matches contract.EmitFlushTimeout (the emitter's
// own timer-flush bound) — the two must stay aligned.
const emitFlushTimeout = 30 * time.Second

// flushEmitter forces the registered buffered emitter to persist its buffer.
// nil emitters (plain emit funcs, fake factories) are a no-op. The context
// is detached from the pool/job cancellation tree so pause, cancel and
// process shutdown still leave the partial results durable; the job's lease
// keeps being renewed by the heartbeat goroutine, which only stops once
// runJob returns.
func (p *Pool) flushEmitter(ctx context.Context, emitter EmitFlusher) error {
	if emitter == nil {
		return nil
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), emitFlushTimeout)
	defer cancel()
	return emitter.Flush(fctx)
}

// heartbeat renews the lease until stop is closed; it cancels the job context
// when the lease is lost.
func (p *Pool) heartbeat(ctx context.Context, job *model.Job, cancel context.CancelFunc) chan struct{} {
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(p.cfg.HeartbeatEvery)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				if err := p.q.Heartbeat(ctx, job.ID, p.cfg.Owner, job.LeaseToken); err != nil {
					// Any failed renewal makes execution unsafe to continue: the
					// lease may already belong to another attempt. Cancellation is
					// required even for transient store errors because the old
					// producer must never acknowledge or keep emitting blindly.
					cancel()
					if errors.Is(err, model.ErrLeaseLost) {
						p.log.Warn("lease lost during execution", "job", job.ID)
					} else {
						p.log.Warn("heartbeat failed; execution cancelled", "job", job.ID, "err", err)
					}
					return
				}
			}
		}
	}()
	return stop
}

func sleepOrStop(ctx context.Context, stop <-chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-stop:
		return false
	case <-t.C:
		return true
	}
}
