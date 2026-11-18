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
	"github.com/xyuxu/xlens/internal/scanner/queue"

	scanexec "github.com/xyuxu/xlens/internal/scanner/exec"
)

// EmitFactory builds a job-scoped emit func (a Finding Merger bound to the
// job's project/scan/stage). Returning an error fails the job without retry.
// ctx is the worker's lease-scoped context: the factory must use it for its
// reads so a cancelled scan stops leasing work instead of finishing the
// lookup on a detached context.
type EmitFactory func(ctx context.Context, job *model.Job) (model.EmitFunc, error)

// Config configures a Pool.
type Config struct {
	Owner          string
	Slots          map[string]int // capability -> concurrent workers (default 1)
	PollInterval   time.Duration
	LeaseTTL       time.Duration
	HeartbeatEvery time.Duration
}

// Pool is the worker plane (MVP runs in-process).
type Pool struct {
	q       *queue.Queue
	execs   map[string]model.Executor
	emit    EmitFactory
	cfg     Config
	log     *slog.Logger
	cancels *cancel.Registry
	running sync.WaitGroup
}

// New builds a Pool.
func New(q *queue.Queue, execs map[string]model.Executor, emit EmitFactory, cfg Config, log *slog.Logger) *Pool {
	if log == nil {
		log = slog.Default()
	}
	if cfg.Owner == "" {
		cfg.Owner = "worker"
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 500 * time.Millisecond
	}
	if cfg.HeartbeatEvery <= 0 {
		cfg.HeartbeatEvery = cfg.LeaseTTL / 3
		if cfg.HeartbeatEvery <= 0 {
			cfg.HeartbeatEvery = 10 * time.Second
		}
	}
	return &Pool{q: q, execs: execs, emit: emit, cfg: cfg, log: log}
}

// WithCancels injects the shared job-cancel registry so pause_graceful/cancel
// can interrupt in-flight jobs.
func (p *Pool) WithCancels(r *cancel.Registry) *Pool { p.cancels = r; return p }

// Run starts all workers and blocks until ctx is done and workers finish.
func (p *Pool) Run(ctx context.Context) error {
	for capName := range p.execs {
		n := p.cfg.Slots[capName]
		if n < 1 {
			n = 1
		}
		for i := 0; i < n; i++ {
			p.running.Add(1)
			go p.loop(ctx, capName)
		}
	}
	p.running.Wait()
	return nil
}

// Capabilities returns the registered executor capabilities.
func (p *Pool) Capabilities() []string {
	out := make([]string, 0, len(p.execs))
	for c := range p.execs {
		out = append(out, c)
	}
	return out
}

func (p *Pool) loop(ctx context.Context, capName string) {
	defer p.running.Done()
	for {
		if ctx.Err() != nil {
			return
		}
		job, err := p.q.Lease(ctx, capName, p.cfg.Owner)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				if !sleepOrDone(ctx, p.cfg.PollInterval) {
					return
				}
				continue
			}
			if ctx.Err() != nil {
				return
			}
			p.log.Warn("lease failed", "capability", capName, "err", err)
			if !sleepOrDone(ctx, p.cfg.PollInterval) {
				return
			}
			continue
		}
		p.runJob(ctx, capName, job)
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
	emit, err := p.emit(ctx, job)
	if err != nil {
		_ = p.q.Fail(ctx, job.ID, p.cfg.Owner, job.LeaseToken, "emit factory: "+err.Error(), false)
		return
	}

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

func sleepOrDone(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
