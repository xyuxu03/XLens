// Worker-side flush lifecycle: the pool must flush every registered buffered
// emitter BEFORE the job's terminal transition (Complete/Fail), a flush
// failure must fail the job (never a fake Complete), interruption
// (pause/cancel/shutdown) still flushes the partial results, and Discard
// releases the emitter after the terminal call.
package worker

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// eventLog gives the fake emitter and the wrapped queue ONE shared ordered
// sequence, so tests can prove lifecycle order exact.
type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *eventLog) record(ev string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, ev)
}

func (l *eventLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.events...)
}

// flushRecorder is the factory-side stand-in for a buffered emitter.
type flushRecorder struct {
	log      *eventLog
	flushErr error
}

func (f *flushRecorder) Flush(context.Context) error {
	f.log.record("flush")
	return f.flushErr
}

func (f *flushRecorder) Discard() { f.log.record("discard") }

// Seal records the terminal seal. The worker discovers it through the
// optional EmitSealer interface before the final flush.
func (f *flushRecorder) Seal() { f.log.record("seal") }

// legacyFlusher implements ONLY the original EmitFlusher surface, on
// purpose as a distinct type (embedding would promote Seal along): factories
// registering it keep the legacy ordering — no seal, flush straight to the
// terminal call.
type legacyFlusher struct {
	log      *eventLog
	flushErr error
}

func (f *legacyFlusher) Flush(context.Context) error {
	f.log.record("flush")
	return f.flushErr
}

func (f *legacyFlusher) Discard() { f.log.record("discard") }

// recordingQueue wraps the real queue and records the terminal calls.
type recordingQueue struct {
	JobQueue
	log *eventLog
}

func (r *recordingQueue) Complete(ctx context.Context, jobID, owner, token string) error {
	r.log.record("complete")
	return r.JobQueue.Complete(ctx, jobID, owner, token)
}

func (r *recordingQueue) Fail(ctx context.Context, jobID, owner, token, errMsg string, retry bool) error {
	r.log.record("fail")
	return r.JobQueue.Fail(ctx, jobID, owner, token, errMsg, retry)
}

// seedFlushStore opens a store with a leasable resolve job and returns the
// recording queue, the event log and the raw store.
func seedFlushStore(t *testing.T) (*recordingQueue, *eventLog, *storage.Store) {
	t.Helper()
	store := storagetest.Open(t)
	seedWorkerScan(t, store)
	base := NewQ(t, store)
	seed(t, base, "resolve", []any{model.ResolveName{Name: "a.example.com"}})
	log := &eventLog{}
	return &recordingQueue{JobQueue: base, log: log}, log, store
}

// flushFactory registers rec on the registration ctx, exactly like
// contract.NewEmitFactory does. These tests exercise the worker's LIFECYCLE
// behavior; the contract suite covers the persistence behavior.
func flushFactory(t *testing.T, rec *flushRecorder) EmitFactory {
	return func(ctx context.Context, job *model.Job) (model.EmitFunc, error) {
		register, ok := EmitFlushRegistration(ctx)
		if !ok {
			t.Error("runJob did not attach the flush registration ctx")
		} else {
			register(rec)
		}
		return func(ctx context.Context, f asset.Finding) error { return nil }, nil
	}
}

func runFlushPool(t *testing.T, q JobQueue, exec model.Executor, factory EmitFactory) (stop func()) {
	pool := New(q, map[string]model.Executor{"resolve": exec}, factory, Config{
		Owner: "flush-test", Slots: map[string]int{"resolve": 1},
		PollInterval: 10 * time.Millisecond, LeaseTTL: 5 * time.Second, HeartbeatEvery: time.Second,
	}, nil)
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Run(runCtx) }()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("pool did not stop")
		}
	}
}

func currentJob(t *testing.T, store *storage.Store) *model.Job {
	t.Helper()
	jobs, err := store.ListJobsByStage(context.Background(), "st1")
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	return jobs[0]
}

func waitTerminalJob(t *testing.T, store *storage.Store) *model.Job {
	t.Helper()
	for i := 0; i < 600; i++ {
		job := currentJob(t, store)
		if job.Status.Terminal() {
			return job
		}
		time.Sleep(10 * time.Millisecond)
	}
	job := currentJob(t, store)
	t.Fatalf("job never reached a terminal state (status %s, err %s)", job.Status, job.Error)
	return nil
}

// emittingExec decodes the seeded resolve input and emits one finding (in
// real pools this is what buffers findings).
func emittingExec() model.Executor {
	return &fakeExec{capability: "resolve", run: func(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
		var names []model.ResolveName
		if err := json.Unmarshal(job.Inputs, &names); err != nil {
			return err
		}
		return emit(ctx, asset.Finding{Type: asset.TypeSubdomain, Value: names[0].Name})
	}}
}

// blockingExec waits until its context is cancelled, mimicking an in-flight
// job hit by pause/cancel/shutdown.
func blockingExec(started chan<- struct{}) model.Executor {
	return &fakeExec{capability: "resolve", run: func(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}}
}

// TestWorkerFlushesBeforeCompleteOrder: the worker seals FIRST (no Emit may
// slip between the final flush and the terminal transition), then flushes,
// then the queue Complete, then Discards the emitter — in exactly that order.
func TestWorkerFlushesBeforeCompleteOrder(t *testing.T) {
	q, log, store := seedFlushStore(t)
	rec := &flushRecorder{log: log}
	stop := runFlushPool(t, q, emittingExec(), flushFactory(t, rec))
	defer stop()

	job := waitTerminalJob(t, store)
	require.Equal(t, model.JobDone, job.Status)
	require.Equal(t, []string{"seal", "flush", "complete", "discard"}, log.snapshot(),
		"seal precedes the final flush, which precedes Complete; discard cleans up after")
}

// TestWorkerFlushFailureNeverFakesComplete: a flush error fails the job —
// Complete is never called for a job whose findings were lost. The job is
// requeued for another attempt after a sealed flush attempt.
func TestWorkerFlushFailureNeverFakesComplete(t *testing.T) {
	q, log, store := seedFlushStore(t)
	rec := &flushRecorder{log: log, flushErr: context.DeadlineExceeded}
	stop := runFlushPool(t, q, emittingExec(), flushFactory(t, rec))
	defer stop()

	job := waitTerminalJob(t, store)
	require.NotEqual(t, model.JobDone, job.Status)
	require.Contains(t, job.Error, "flush", "the failure names the flush")
	seq := log.snapshot()
	require.NotContains(t, seq, "complete", "Complete must never run after a failed flush")
	require.Equal(t, "seal", seq[0], "the seal precedes even the failing flush")
	// Every attempt followed the full lifecycle: seal → flush → fail → discard.
	for i, ev := range seq {
		switch ev {
		case "fail":
			require.Equal(t, "flush", seq[i-1], "fail only after a flush attempt")
		case "discard":
			require.Equal(t, "fail", seq[i-1], "discard is last in each attempt")
		}
	}
}

// TestWorkerInterruptedStillFlushes: pause/cancel interrupts the executor
// mid-run; the detached flush still runs before Fail requeues the job, so
// partial results are kept and nothing is silently lost.
func TestWorkerInterruptedStillFlushes(t *testing.T) {
	q, log, store := seedFlushStore(t)
	rec := &flushRecorder{log: log}
	started := make(chan struct{})
	stop := runFlushPool(t, q, blockingExec(started), flushFactory(t, rec))

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("executor never started")
	}
	stop() // "pause": shutdown reclaims the in-flight job

	seq := log.snapshot()
	require.Equal(t, []string{"seal", "flush", "fail", "discard"}, seq,
		"the interrupted attempt sealed, flushed before the requeue and discarded after")
	job := currentJob(t, store)
	require.NotEqual(t, model.JobDone, job.Status)
	require.Contains(t, job.Error, "interrupted")
}

// TestWorkerPanickingExecutorFlushesToo: a panic is recovered into a job
// failure; the buffered findings still reach the store first — with the
// seal guaranteeing no emit raced into the post-panic window.
func TestWorkerPanickingExecutorFlushesToo(t *testing.T) {
	q, log, store := seedFlushStore(t)
	rec := &flushRecorder{log: log}
	exec := &fakeExec{capability: "resolve", run: func(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
		if err := emit(ctx, asset.Finding{Type: asset.TypeSubdomain, Value: "a.example.com"}); err != nil {
			return err
		}
		panic("boom")
	}}
	stop := runFlushPool(t, q, exec, flushFactory(t, rec))
	defer stop()

	job := waitTerminalJob(t, store)
	require.NotEqual(t, model.JobDone, job.Status, "a panicking executor never completes")
	seq := log.snapshot()
	require.Contains(t, seq, "flush")
	require.NotContains(t, seq, "complete")
	require.Equal(t, "seal", seq[0], "every attempt seals before its flush")
}

// TestWorkerLegacyFlusherWithoutSeal: an emitter implementing only the
// original EmitFlusher surface keeps the legacy lifecycle exactly — no
// seal observation, flush straight to Complete, then Discard.
func TestWorkerLegacyFlusherWithoutSeal(t *testing.T) {
	q, log, store := seedFlushStore(t)
	rec := &legacyFlusher{log: log}
	factory := func(ctx context.Context, job *model.Job) (model.EmitFunc, error) {
		register, ok := EmitFlushRegistration(ctx)
		if !ok {
			t.Error("runJob did not attach the flush registration ctx")
		} else {
			register(rec)
		}
		return func(ctx context.Context, f asset.Finding) error { return nil }, nil
	}
	stop := runFlushPool(t, q, emittingExec(), factory)
	defer stop()

	job := waitTerminalJob(t, store)
	require.Equal(t, model.JobDone, job.Status, "legacy emitters complete as before")
	require.NotContains(t, log.snapshot(), "seal", "no seal is invented for legacy emitters")
	require.Equal(t, []string{"flush", "complete", "discard"}, log.snapshot())
}
