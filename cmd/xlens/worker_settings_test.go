package main_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestWorkerSettingsLoadBeforeRunAndHotResize pins the startup contract of
// the worker-slot settings service: Load applies the persisted plan BEFORE the
// pool starts (targets are remembered as pre-Run pending), Update hot-resizes
// a running pool, and a corrupt persisted row is a loud startup error instead
// of a silent default.
func TestWorkerSettingsLoadBeforeRunAndHotResize(t *testing.T) {
	ctx := t.Context()
	store := storagetest.Open(t)
	require.NoError(t, store.SetSetting(ctx, "engine.workers", `{"capabilities":{"resolve":3}}`))

	q := queue.New(store, queue.WithLeaseTTL(5*time.Second), queue.WithMaxAttempts(1))
	emit := contract.NewEmitFactory(store, store, count.NewStageFindings(), nil)
	execs := fakeResolveExecs()
	wpool := worker.New(q, execs, emit, worker.Config{
		Owner: "test", Slots: map[string]int{"resolve": 1}, LeaseTTL: 5 * time.Second,
	}, nil)

	settings := platform.NewWorkerSettingsService(wpool, store)
	_, err := settings.Load(ctx)
	require.NoError(t, err, "a valid persisted plan must load at startup")
	n, err := wpool.TargetSlots("resolve")
	require.NoError(t, err)
	require.Equal(t, 3, n, "the persisted target must apply before Run")

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { _ = wpool.Run(runCtx) }()

	_, err = settings.Update(ctx, platform.WorkerSettings{Capabilities: map[string]int{"resolve": 5}})
	require.NoError(t, err, "the API can hot-resize once the pool runs")
	n, err = wpool.TargetSlots("resolve")
	require.NoError(t, err)
	require.Equal(t, 5, n)

	// A corrupt persisted row must fail Load (and therefore startup), never
	// silently fall back to defaults.
	require.NoError(t, store.SetSetting(ctx, "engine.workers", "{not-json"))
	_, err = platform.NewWorkerSettingsService(wpool, store).Load(ctx)
	require.Error(t, err)
	require.True(t, contract.IsValidation(err), "corrupt settings surface a transport-mappable error: %v", err)
}
