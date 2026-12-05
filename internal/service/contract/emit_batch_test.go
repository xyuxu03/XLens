package contract

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// ---------------------------------------------------------------------------
// bufferedEmitter mechanics (pure unit tests, no database)
// ---------------------------------------------------------------------------

type sinkRecorder struct {
	mu     sync.Mutex
	blocks [][]asset.Finding
	errOn  int // 1-based flush call that must fail
	calls  int
}

func (s *sinkRecorder) flush(_ context.Context, batch []asset.Finding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.errOn > 0 && s.calls == s.errOn {
		return errors.New("sink boom")
	}
	cp := make([]asset.Finding, len(batch))
	copy(cp, batch)
	s.blocks = append(s.blocks, cp)
	return nil
}

func (s *sinkRecorder) total() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, b := range s.blocks {
		n += len(b)
	}
	return n
}

func (s *sinkRecorder) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func testFinding(v string) asset.Finding {
	return asset.Finding{Type: asset.TypeSubdomain, Value: v}
}

func TestBufferedEmitterFlushesAtBatchSize(t *testing.T) {
	sink := &sinkRecorder{}
	e := newBufferedEmitter(sink.flush, context.Background(), 3, time.Hour)
	for _, v := range []string{"a", "b", "c"} {
		require.NoError(t, e.Emit(context.Background(), testFinding(v)))
	}
	require.Equal(t, 1, sink.callCount(), "reaching the batch size flushes synchronously")
	require.Equal(t, []asset.Finding{testFinding("a"), testFinding("b"), testFinding("c")}, sink.blocks[0])
	time.Sleep(30 * time.Millisecond)
	require.Equal(t, 1, sink.callCount(), "no stray timer flush lands afterwards")
}

func TestBufferedEmitterFlushesOnInterval(t *testing.T) {
	sink := &sinkRecorder{}
	e := newBufferedEmitter(sink.flush, context.Background(), 1000, 20*time.Millisecond)
	require.NoError(t, e.Emit(context.Background(), testFinding("a")))
	require.NoError(t, e.Emit(context.Background(), testFinding("b")))
	require.Eventually(t, func() bool { return sink.total() == 2 }, time.Second, 5*time.Millisecond,
		"the interval window flushes the pending findings")
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, 1, sink.callCount(), "the window closes after firing: no repeated empty flush")
}

func TestBufferedEmitterStickyFlushFailure(t *testing.T) {
	sink := &sinkRecorder{errOn: 1}
	e := newBufferedEmitter(sink.flush, context.Background(), 2, time.Hour)
	require.NoError(t, e.Emit(context.Background(), testFinding("a")))
	// The emit that fills the window triggers the flush synchronously and
	// reports its failure: the executor must see it.
	err := e.Emit(context.Background(), testFinding("b"))
	require.Error(t, err)
	require.Contains(t, err.Error(), "sink boom")
	require.Equal(t, 1, sink.callCount())
	// Everything after the failed flush reports the failure; the dropped
	// batch is never silently retried.
	require.Error(t, e.Emit(context.Background(), testFinding("c")))
	require.Error(t, e.Flush(context.Background()))
	require.Equal(t, 1, sink.callCount(), "failed batch is dropped, never re-sunk")
}

func TestBufferedEmitterDiscardStopsEverything(t *testing.T) {
	sink := &sinkRecorder{}
	e := newBufferedEmitter(sink.flush, context.Background(), 1000, 20*time.Millisecond)
	require.NoError(t, e.Emit(context.Background(), testFinding("a")))
	e.Discard()
	require.Equal(t, 0, sink.callCount(), "discard drops the window without writing it")
	require.Error(t, e.Emit(context.Background(), testFinding("b")), "late executor emits are rejected")
	require.Error(t, e.Flush(context.Background()))
	time.Sleep(60 * time.Millisecond)
	require.Equal(t, 0, sink.callCount(), "the flush window timer is stopped: no late flush")
}

func TestBufferedEmitterFlushEmptyIsNoop(t *testing.T) {
	sink := &sinkRecorder{}
	e := newBufferedEmitter(sink.flush, context.Background(), 10, time.Hour)
	require.NoError(t, e.Flush(context.Background()))
	require.Equal(t, 0, sink.callCount())
}

// TestBufferedEmitterConcurrentEmitFlush drives concurrent Emit, timer flush
// and explicit Flush (the worker's terminal flush) to keep -race honest:
// every finding must land in exactly one flush block.
func TestBufferedEmitterConcurrentEmitFlush(t *testing.T) {
	sink := &sinkRecorder{}
	e := newBufferedEmitter(sink.flush, context.Background(), 8, 5*time.Millisecond)
	const writers, each = 8, 50
	var writersWG sync.WaitGroup
	for w := 0; w < writers; w++ {
		writersWG.Add(1)
		go func() {
			defer writersWG.Done()
			for i := 0; i < each; i++ {
				if err := e.Emit(context.Background(), testFinding("w")); err != nil {
					t.Errorf("emit: %v", err)
					return
				}
			}
		}()
	}
	// A straggler goroutine keeps forcing flushes like the timer/worker do.
	sweeperDone := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(sweeperDone)
		for {
			select {
			case <-stop:
				return
			default:
				_ = e.Flush(context.Background())
				time.Sleep(2 * time.Millisecond)
			}
		}
	}()
	writersWG.Wait()
	close(stop)
	<-sweeperDone
	require.NoError(t, e.Flush(context.Background()), "the terminal flush persists the tail")
	require.Equal(t, writers*each, sink.total(), "no finding lost or duplicated")
	e.Discard()
}

// TestBufferedEmitterAutoFlushDetachedFromCancel is the regression for the
// shutdown-cancel trap: the timer flush ran on the raw pool ctx, so a
// pool shutdown cancelled the WRITE itself, made it a sticky failure and the
// worker's later (detached) final Flush dropped the intact buffer. The timer
// flush must behave exactly like the worker's terminal flush: detached from
// cancellation, bounded by EmitFlushTimeout, while a real DB error still
// sets the sticky failure.
func TestBufferedEmitterAutoFlushDetachedFromCancel(t *testing.T) {
	// A sink that would fail immediately when the ctx is cancelled —
	// proving the flush ctx is NOT the cancelled base ctx.
	sink := func(ctx context.Context, batch []asset.Finding) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(batch) == 0 {
			return errors.New("sink boom (transient)")
		}
		return nil
	}
	poolCtx, cancelPool := context.WithCancel(context.Background())
	e := newBufferedEmitter(sink, poolCtx, 1000, 20*time.Millisecond)

	require.NoError(t, e.Emit(context.Background(), testFinding("a")))
	// "Shutdown": cancel the pool BEFORE the flush window fires.
	cancelPool()
	// Let the timer fire well past the window.
	time.Sleep(120 * time.Millisecond)

	// The buffered finding survived shutdown: the final flush (the worker
	// calls it without cancel) persists the intact buffer instead of
	// reporting a manufactured sticky "context canceled".
	require.NoError(t, e.Flush(context.Background()))
	e.Discard()
}

// cancelAwareSink records the ctx state its flushes saw.
type cancelAwareSink struct {
	mu     sync.Mutex
	blocks [][]asset.Finding
	calls  int
	ctxErr []error
}

func (s *cancelAwareSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *cancelAwareSink) flush(ctx context.Context, batch []asset.Finding) error {
	s.mu.Lock()
	s.calls++
	s.ctxErr = append(s.ctxErr, ctx.Err())
	cp := append([]asset.Finding(nil), batch...)
	s.blocks = append(s.blocks, cp)
	cancelled := ctx.Err()
	s.mu.Unlock()
	return cancelled
}

// TestBufferedEmitterAutoFlushPersistsAfterPoolCancel: explicitly cancel the
// base ctx, let the WINDOW flush fire under cancellation, and the finding
// must still be persisted exactly once (was: sticky failure + dropped buffer).
// The flush ctx observed by the sink must not be cancelled.
func TestBufferedEmitterAutoFlushPersistsAfterPoolCancel(t *testing.T) {
	sink := &cancelAwareSink{}
	poolCtx, cancelPool := context.WithCancel(context.Background())
	e := newBufferedEmitter(sink.flush, poolCtx, 1000, 20*time.Millisecond)

	require.NoError(t, e.Emit(context.Background(), testFinding("a")))
	cancelPool()
	require.Eventually(t, func() bool { return sink.count() >= 1 }, time.Second, 5*time.Millisecond,
		"the window flush fires even though the pool ctx is cancelled")

	sink.mu.Lock()
	defer sink.mu.Unlock()
	require.Len(t, sink.blocks, 1)
	require.Len(t, sink.blocks[0], 1)
	require.NoError(t, sink.ctxErr[0], "the timer flush must run detached from the cancelled base ctx")

	// No sticky failure: the worker's final flush is a no-op, not an error.
	require.NoError(t, e.Flush(context.Background()))
	e.Discard()
}

// TestBufferedEmitterStickyFailureStillApplies: detaching from cancellation
// must NOT extend to real sink errors — those stay sticky (job requeue).
func TestBufferedEmitterStickyFailureStillApplies(t *testing.T) {
	var attempts atomic.Int32
	failAll := func(context.Context, []asset.Finding) error {
		attempts.Add(1)
		return errors.New("db down")
	}
	e := newBufferedEmitter(failAll, context.Background(), 1, time.Hour)
	require.Error(t, e.Emit(context.Background(), testFinding("a")), "batch-size flush surfaces the sink error")
	require.Error(t, e.Flush(context.Background()))
	require.Error(t, e.Emit(context.Background(), testFinding("b")))
	require.Equal(t, int32(1), attempts.Load(), "sticky emitter never re-sinks")
}

// TestBufferedEmitterNoGoroutineLeak: after Flush/Discard the AfterFunc
// window is gone — the goroutine count returns to its baseline.
func TestBufferedEmitterNoGoroutineLeak(t *testing.T) {
	before := runtime.NumGoroutine()
	for i := 0; i < 32; i++ {
		sink := &sinkRecorder{}
		e := newBufferedEmitter(sink.flush, context.Background(), 4, 5*time.Millisecond)
		for j := 0; j < 10; j++ {
			require.NoError(t, e.Emit(context.Background(), testFinding("x")))
		}
		require.NoError(t, e.Flush(context.Background()))
		e.Discard()
	}
	require.Eventually(t, func() bool { return runtime.NumGoroutine() <= before+3 },
		2*time.Second, 10*time.Millisecond)
}

// TestBufferedEmitterSealCoversAcceptedSet: sealing closes the emitter for
// further finds and parks the buffer for exactly one terminal flush —
// everything acknowledged before the seal is persisted, post-seal Emits
// fail explicitly, and the flush timer stands down.
func TestBufferedEmitterSealCoversAcceptedSet(t *testing.T) {
	sink := &sinkRecorder{}
	e := newBufferedEmitter(sink.flush, context.Background(), 1000, 20*time.Millisecond)
	require.NoError(t, e.Emit(context.Background(), testFinding("a")))
	require.NoError(t, e.Emit(context.Background(), testFinding("b")))

	e.Seal()
	// Post-seal Emit is an explicit error for straggling executor goroutines.
	require.ErrorIs(t, e.Emit(context.Background(), testFinding("late")), errEmitterSealed)
	// The timer stood down: nothing flushes on its own after the seal.
	time.Sleep(60 * time.Millisecond)
	require.Zero(t, sink.callCount(), "no timer flush between Seal and the terminal Flush")

	// The terminal flush persists the whole accepted set.
	require.NoError(t, e.Flush(context.Background()))
	require.Equal(t, []asset.Finding{testFinding("a"), testFinding("b")}, sink.blocks[0])
	// And the sealed buffer is gone: a further Flush is a no-op.
	require.NoError(t, e.Flush(context.Background()))
	require.Equal(t, 1, sink.callCount())
	e.Discard()
	// After Discard the reject reason changes to the terminal one.
	require.ErrorIs(t, e.Emit(context.Background(), testFinding("later")), errEmitterDiscarded)
}

// TestBufferedEmitterSealRaceWithEmitters: concurrent Emit racing a Seal is
// partitioned exactly — every call either returned nil (accepted: flushed
// by the terminal flush) or errEmitterSealed (rejected: nothing was
// silently dropped). No outcome between the two, no lost finding.
func TestBufferedEmitterSealRaceWithEmitters(t *testing.T) {
	sink := &sinkRecorder{}
	e := newBufferedEmitter(sink.flush, context.Background(), 1<<20, time.Hour) // huge: flushes only via Flush()

	const writers, each = 8, 200
	var (
		wg       sync.WaitGroup
		accepted atomic.Int32
		rejected atomic.Int32
	)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < each; i++ {
				err := e.Emit(context.Background(), testFinding("r"))
				switch {
				case err == nil:
					accepted.Add(1)
				case errors.Is(err, errEmitterSealed):
					rejected.Add(1)
				default:
					t.Errorf("emit outcome neither accepted nor sealed-error: %v", err)
				}
			}
		}(w)
	}
	// Seal concurrently with the writers.
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(200 * time.Microsecond)
		e.Seal()
	}()
	wg.Wait()

	require.NoError(t, e.Flush(context.Background()), "the terminal flush persists the accepted set")
	require.Equal(t, int(accepted.Load()), sink.total(),
		"every Emit that returned nil is persisted; none is lost or duplicated")
	require.Equal(t, (writers*each)-int(accepted.Load()), int(rejected.Load()),
		"every other call was explicitly rejected")
	e.Discard()
}

// TestBufferedEmitterSealFlushConcurrent: Seal racing a concurrent flusher
// (the timer or the worker) keeps exactly-once persistence: flushMu
// serializes the writes and the sealed buffer goes out with one of them.
func TestBufferedEmitterSealFlushConcurrent(t *testing.T) {
	sink := &sinkRecorder{}
	e := newBufferedEmitter(sink.flush, context.Background(), 64, time.Hour)

	const n = 500
	for i := 0; i < n; i++ {
		require.NoError(t, e.Emit(context.Background(), testFinding("c")))
	}
	e.Seal()

	// Many concurrent flush attempts on the sealed emitter.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := e.Flush(context.Background()); err != nil {
				t.Errorf("flush after seal: %v", err)
			}
		}()
	}
	wg.Wait()
	require.Equal(t, n, sink.total(), "sealed buffer written exactly once, nothing lost")
	e.Discard()
}

// ---------------------------------------------------------------------------
// NewEmitFactory end-to-end against real PostgreSQL
// ---------------------------------------------------------------------------

func seedEmitStore(t *testing.T) *storage.Store {
	t.Helper()
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScanWithStage(t, store, "p1", "s1", "st-s1")
	return store
}

func emitJob() *model.Job {
	return &model.Job{ScanID: "s1", StageID: "st-s1", Capability: "resolve"}
}

func TestEmitFactoryBuffersAndFlushesToStore(t *testing.T) {
	store := seedEmitStore(t)
	findings := count.NewStageFindings()
	ctx := context.Background()

	factory := NewEmitFactory(store, store, findings, nil)
	var emitter worker.EmitFlusher
	fctx := worker.WithEmitFlushRegistration(ctx, &emitter)
	emit, err := factory(fctx, emitJob())
	require.NoError(t, err)
	require.NotNil(t, emitter, "the buffered emitter registers itself on the factory ctx")

	// Under the default 256-batch config the buffered finding is invisible
	// until a flush happens.
	require.NoError(t, emit(ctx, asset.Finding{Type: asset.TypeSubdomain, Value: "a.example.com"}))
	assets, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Empty(t, assets, "buffered finding is not visible before flush")
	require.Equal(t, 0, findings.Get("st-s1"), "the stage counter waits for durability")

	require.NoError(t, emit(ctx, asset.Finding{Type: asset.TypeSubdomain, Value: "b.example.com"}))
	require.NoError(t, emitter.Flush(ctx))

	assets, err = store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Len(t, assets, 2)
	obs, err := store.ListObservations(ctx, model.ObservationQuery{ScanID: "s1"})
	require.NoError(t, err)
	require.Len(t, obs, 2)
	events, err := store.ListEventsByType(ctx, "s1", 0, scheduler.EvAssetDiscovered, 0)
	require.NoError(t, err)
	require.Len(t, events, 2, "one asset_discovered event per ingested finding")
	require.Equal(t, map[string]any{"asset_type": "subdomain", "value": "a.example.com", "source": ""}, events[0].Payload)
	require.Less(t, events[0].Seq, events[1].Seq, "event order is stable")
	require.Equal(t, 2, findings.Get("st-s1"))
	emitter.Discard()

	// Late emits after Discard error instead of buffering forever.
	require.Error(t, emit(ctx, asset.Finding{Type: asset.TypeSubdomain, Value: "c.example.com"}))
}

// TestEmitFactoryFactoryWithoutRegistrationContext: invoked outside a worker
// pool the factory still yields a working emit func whose batches are
// eventually flushed by the 1s window (tools/tests may embrace that).
func TestEmitFactoryFactoryWithoutRegistrationContext(t *testing.T) {
	store := seedEmitStore(t)
	ctx := context.Background()
	factory := NewEmitFactory(store, store, count.NewStageFindings(), nil)
	emit, err := factory(ctx, emitJob())
	require.NoError(t, err)
	require.NoError(t, emit(ctx, asset.Finding{Type: asset.TypeSubdomain, Value: "zap.example.com"}))
	require.Eventually(t, func() bool {
		assets, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1"})
		return err == nil && len(assets) == 1
	}, 3*time.Second, 20*time.Millisecond, "the 1s window flushes without a worker")
}

// TestEmitFactoryEndStateMatchesSinglePath: the same findings driven through
// the buffered flush must leave exactly the state the per-finding
// merger.Process + AppendEvent path leaves (attrs/tags/source/observations
// and the discovery event payload).
func TestEmitFactoryEndStateMatchesSinglePath(t *testing.T) {
	batchStore := seedEmitStore(t)
	singleStore := seedEmitStore(t)
	ctx := context.Background()
	findings := []asset.Finding{
		{Type: asset.TypeSubdomain, Value: "a.example.com", Source: "subfinder", Attrs: map[string]any{"title": "A"},
			Relations: []asset.FindingRelation{
				{Relation: asset.RelResolvesTo, Target: asset.Ref{Type: asset.TypeIP, Value: "203.0.113.7"}},
			}},
		{Type: asset.TypePort, Value: "203.0.113.7/443/tcp", Source: "naabu"},
		{Type: asset.TypeEndpoint, Value: "GET https://a.example.com/login", Source: "katana",
			Attrs: map[string]any{"status_code": 401}},
	}

	// Reference: the historical per-finding path.
	{
		scope, err := merger.NewScope(nil, nil)
		require.NoError(t, err)
		m := merger.New(singleStore, merger.Config{
			ProjectID: "p1", ScanID: "s1", StageID: "st-s1", Capability: "resolve",
			Scope: scope, Enforcement: merger.Strict,
		}, nil)
		for _, f := range findings {
			ok, err := m.Process(ctx, f)
			require.NoError(t, err)
			require.True(t, ok)
			_, _ = singleStore.AppendEvent(ctx, &model.ScanEvent{
				ScanID: "s1", Type: scheduler.EvAssetDiscovered,
				Payload:   map[string]any{"asset_type": string(f.Type), "value": f.Value, "source": f.Source},
				CreatedAt: time.Now(),
			})
		}
	}

	counter := count.NewStageFindings()
	factory := NewEmitFactory(batchStore, batchStore, counter, nil)
	emitter, err := driveFactory(t, ctx, factory, emitJob(), findings)
	require.NoError(t, err)
	if emitter != nil {
		emitter.Discard()
	}

	bAssets, err := batchStore.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	sAssets, err := singleStore.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	single := map[string]asset.Asset{}
	for _, a := range sAssets {
		single[string(a.Type)+"|"+a.Value] = *a
	}
	require.Len(t, bAssets, len(single), "same asset count as the single path")
	for _, ba := range bAssets {
		sa, ok := single[string(ba.Type)+"|"+ba.Value]
		require.True(t, ok, "unexpected batch asset %s/%s", ba.Type, ba.Value)
		require.Equal(t, sa.Attrs, ba.Attrs, "attr parity for %s", ba.Value)
		require.ElementsMatch(t, sa.Tags, ba.Tags, "tag parity for %s", ba.Value)
		require.Equal(t, sa.Source, ba.Source)
	}

	bObs, err := batchStore.ListObservations(ctx, model.ObservationQuery{ScanID: "s1"})
	require.NoError(t, err)
	sObs, err := singleStore.ListObservations(ctx, model.ObservationQuery{ScanID: "s1"})
	require.NoError(t, err)
	require.Len(t, bObs, len(sObs))

	bEvents, err := batchStore.ListEventsByType(ctx, "s1", 0, scheduler.EvAssetDiscovered, 0)
	require.NoError(t, err)
	sEvents, err := singleStore.ListEventsByType(ctx, "s1", 0, scheduler.EvAssetDiscovered, 0)
	require.NoError(t, err)
	require.Len(t, bEvents, len(sEvents))
	for i := range sEvents {
		require.Equal(t, sEvents[i].Payload, bEvents[i].Payload, "event payload parity in order")
	}
	require.Equal(t, len(sEvents), counter.Get("st-s1"))
}

// driveFactory invokes the factory the way the worker does: the ctx carries
// the flush registration, findings go through the returned emit func and the
// emitter is flushed as runJob's terminal flush.
func driveFactory(t *testing.T, ctx context.Context, factory worker.EmitFactory, job *model.Job, findings []asset.Finding) (worker.EmitFlusher, error) {
	t.Helper()
	var emitter worker.EmitFlusher
	fctx := worker.WithEmitFlushRegistration(ctx, &emitter)
	emit, err := factory(fctx, job)
	if err != nil {
		return emitter, err
	}
	for _, f := range findings {
		if err := emit(ctx, f); err != nil {
			_ = flushRegistered(emitter)
			return emitter, err
		}
	}
	flushErr := flushRegistered(emitter)
	return emitter, flushErr
}

func flushRegistered(emitter worker.EmitFlusher) error {
	if emitter == nil {
		return nil
	}
	return emitter.Flush(context.Background())
}

// TestEmitFactoryBlobFailureFailsWholeFlush: a broken content store must
// fail the whole flush — never an asset whose evidence blob is missing.
// The batch transaction rolls back both the blob and the asset.
func TestEmitFactoryBlobFailureFailsWholeFlush(t *testing.T) {
	store, db := storagetest.OpenWithDB(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScanWithStage(t, store, "p1", "s1", "st-s1")
	ctx := context.Background()

	// Break the evidence table only after the schema/migrations are done.
	_, err := db.ExecContext(ctx, `DROP TABLE content_blob`)
	require.NoError(t, err)

	counter := count.NewStageFindings()
	factory := NewEmitFactory(store, store, counter, nil)
	emitter, driveErr := driveFactory(t, ctx, factory, emitJob(), []asset.Finding{
		{Type: asset.TypeSecret, Value: "AKIAIOSFODNN7EXAMPLE", Source: "sensitive_scan",
			Content: &asset.FindingContent{ContentType: "text/html", Body: []byte("api_key=AKIAIOSFODNN7EXAMPLE")}},
		{Type: asset.TypeSubdomain, Value: "plain.example.com", Source: "subfinder"},
	})
	require.Error(t, driveErr, "the flush fails with the broken evidence store")
	if emitter != nil {
		emitter.Discard()
	}

	assets, err := store.ListAssets(ctx, asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Empty(t, assets, "no asset may survive a rolled-back flush")
	obs, err := store.ListObservations(ctx, model.ObservationQuery{ScanID: "s1"})
	require.NoError(t, err)
	require.Empty(t, obs, "no observation may survive a rolled-back flush")
	events, err := store.ListEventsByType(ctx, "s1", 0, scheduler.EvAssetDiscovered, 0)
	require.NoError(t, err)
	require.Empty(t, events, "no asset_discovered event may survive a rolled-back flush")
	require.Zero(t, counter.Get("st-s1"), "the counter did not count the rolled-back findings")
}
