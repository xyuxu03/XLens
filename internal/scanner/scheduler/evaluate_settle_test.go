package scheduler_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/capability/capabilitytest"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// schedSettleView is one single-statement snapshot of a scan's terminal
// transition: the status and the terminal-event counts come from the SAME
// database read, so a mismatch is a real commit-atomicity violation and not a
// two-query race of the reader. This mirrors the storage-layer settle test.
type schedSettleView struct {
	status    string
	completed int
	failed    int
}

func readSchedSettleView(ctx context.Context, db *sql.DB, scanID string) (schedSettleView, error) {
	var v schedSettleView
	err := db.QueryRowContext(ctx, `
SELECT s.status,
       (SELECT COUNT(*) FROM scan_event e WHERE e.scan_id = s.id AND e.type = 'scan_completed'),
       (SELECT COUNT(*) FROM scan_event e WHERE e.scan_id = s.id AND e.type = 'scan_failed')
FROM scan s WHERE s.id = $1`, scanID).Scan(&v.status, &v.completed, &v.failed)
	return v, err
}

// noopEmitFactory keeps the settle tests about settlement: scans emit nothing,
// so terminal status/progress/events are the only moving parts.
func noopEmitFactory(_ context.Context, _ *model.Job) (model.EmitFunc, error) {
	return func(context.Context, asset.Finding) error { return nil }, nil
}

// newSettleStack wires the shared scheduler+worker loop of the two settle
// tests (findings counter included so the settle payload reflects the real
// counter fold) and runs both loops in the background.
func newSettleStack(t *testing.T, store *storage.Store, execs map[string]model.Executor, onScanComplete func(context.Context, string)) (context.Context, func()) {
	t.Helper()
	q := queue.New(store, queue.WithLeaseTTL(2*time.Second))
	reg := cancel.New()
	findings := count.NewStageFindings()
	sch := scheduler.New(store, q, scheduler.Config{PollInterval: 10 * time.Millisecond}, nil).
		WithCancels(reg).
		WithFindings(findings)
	if onScanComplete != nil {
		sch = sch.WithOnScanComplete(onScanComplete)
	}
	pool := worker.New(q, execs, noopEmitFactory, worker.Config{
		Owner: "w", PollInterval: 10 * time.Millisecond, LeaseTTL: 2 * time.Second,
	}, nil).WithCancels(reg)

	ctx, stop := context.WithCancel(context.Background())
	go func() { _ = sch.Run(ctx) }()
	go func() { _ = pool.Run(ctx) }()
	return ctx, stop
}

// TestSchedulerSettlesTerminalStatusAndEventTogether drives 22 real scans
// through the scheduler+worker and keeps a hot poller (no sleeps) that, at the
// FIRST observation of a terminal status, requires the matching terminal event
// in the same single-statement snapshot — the exact production read window
// where the old settle (status commit first, event appended separately) let a
// terminal scan appear without its scan_completed event.
func TestSchedulerSettlesTerminalStatusAndEventTogether(t *testing.T) {
	store, db := storagetest.OpenWithDB(t)
	storagetest.SeedProject(t, store, "p1")

	execs := map[string]model.Executor{
		"port_scan": exec.Port(&capabilitytest.FakePortScanner{Results: []capability.PortResult{
			{IP: "203.0.113.1", Port: 443, Proto: "tcp", TLS: true},
		}}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
	}

	hookCh := make(chan string, 64)
	ctx, stop := newSettleStack(t, store, execs, func(_ context.Context, scanID string) { hookCh <- scanID })
	defer stop()

	// 22 scans (>= the required 20 observations), each a single required
	// port_scan phase over one target — all settle completed.
	const scanCount = 22
	ids := make([]string, 0, scanCount)
	owned := make(map[string]bool, scanCount)
	for i := 0; i < scanCount; i++ {
		plan := persistPlan(t, store, "port_scan", []string{"203.0.113.1"})
		ids = append(ids, plan.Scan.ID)
		owned[plan.Scan.ID] = true
	}

	// Hot poller: round-robin over the scans, checking each on every pass
	// until its terminal transition is observed together with (in the same
	// read) exactly one terminal event. No sleeps: the loop is bounded by the
	// deadline and by every scan settling (the scheduler+worker run above).
	remainder := make(map[string]bool, scanCount)
	for _, id := range ids {
		remainder[id] = true
	}
	deadline := time.Now().Add(30 * time.Second)
	for len(remainder) > 0 {
		require.False(t, time.Now().After(deadline), "scans did not settle in time: %d left", len(remainder))
		for _, id := range ids {
			if !remainder[id] {
				continue
			}
			v, err := readSchedSettleView(ctx, db, id)
			require.NoError(t, err)
			switch v.status {
			case string(model.ScanPending), string(model.ScanRunning):
				// Pre-settle invariant in the same snapshot: no terminal
				// event may be visible before the terminal status.
				require.Zero(t, v.completed, "scan %s: scan_completed visible before the terminal status", id)
				require.Zero(t, v.failed, "scan %s: scan_failed visible before the terminal status", id)
			case string(model.ScanCompleted):
				require.Equal(t, 1, v.completed, "scan %s: completed status must carry exactly one scan_completed", id)
				require.Zero(t, v.failed, "scan %s: completed status must not carry scan_failed", id)
				delete(remainder, id)
			default:
				t.Fatalf("scan %s: unexpected status %q (completed=%d failed=%d)", id, v.status, v.completed, v.failed)
			}
		}
	}

	// Post-settle contracts: exactly one terminal event per scan, its seq is
	// the last of the run, and the payload carries the final progress.
	for _, id := range ids {
		sc, err := store.GetScan(ctx, id)
		require.NoError(t, err)
		require.Equal(t, model.ScanCompleted, sc.Status)

		events, err := store.ListEvents(ctx, id, 0, 200)
		require.NoError(t, err)
		require.NotEmpty(t, events)
		var terminal *model.ScanEvent
		maxSeq := int64(0)
		for _, ev := range events {
			require.NotEqual(t, scheduler.EvScanFailed, ev.Type, "completed scan must not carry scan_failed")
			if ev.Type == scheduler.EvScanCompleted {
				require.Nil(t, terminal, "scan %s: exactly one scan_completed event", id)
				terminal = ev
			}
			if ev.Seq > maxSeq {
				maxSeq = ev.Seq
			}
		}
		require.NotNil(t, terminal, "scan %s: scan_completed must be present", id)
		require.Equal(t, maxSeq, terminal.Seq, "scan %s: the terminal event must be the last of the run's events", id)
		require.Equal(t, string(model.ScanCompleted), terminal.Payload["status"])
		require.EqualValues(t, sc.Progress.Findings, terminal.Payload["findings"])
		require.EqualValues(t, sc.Progress.Done, terminal.Payload["done"])
		require.EqualValues(t, sc.Progress.TotalJobs, terminal.Payload["total"])
		require.NotContains(t, terminal.Payload, "error")
	}

	// fireComplete still runs AFTER the settlement commit: one hook event per
	// completed scan, collected without polling sleeps.
	hooked := make(map[string]bool, scanCount)
	for len(hooked) < scanCount {
		select {
		case id := <-hookCh:
			require.True(t, owned[id], "unexpected scan id from on_scan_complete: %s", id)
			hooked[id] = true
		case <-time.After(30 * time.Second):
			t.Fatalf("on_scan_complete fired for %d of %d scans", len(hooked), scanCount)
		}
	}
	require.Len(t, hooked, scanCount, "exactly one hook per completed scan")
}

// TestSchedulerFailedSettleEmitsOnlyScanFailed drives a scan whose required
// phase fails and asserts — immediately at the terminal observation — that a
// failed settle carries exactly one scan_failed (never a scan_completed), with
// the required-failure error in the payload and the terminal event ordered
// last. The optional second phase must not rescue the scan from failing.
func TestSchedulerFailedSettleEmitsOnlyScanFailed(t *testing.T) {
	store, db := storagetest.OpenWithDB(t)
	storagetest.SeedProject(t, store, "p1")

	tmpl := &pipeline.Template{Name: "settle-failed", Stages: []pipeline.StageTemplate{
		{Name: "port", Capability: pipeline.CapPortScan, Inputs: []pipeline.InputEdge{{From: pipeline.TargetSetSource, Convert: "targets_to_port_targets"}}},
		{Name: "http", Capability: pipeline.CapHTTPProbe, Optional: true,
			Inputs: []pipeline.InputEdge{{From: "port", Convert: "port_records_to_probe_targets"}}},
	}}
	plan := persistRecipeTemplate(t, store, tmpl, []string{"203.0.113.7"})
	id := plan.Scan.ID

	execs := map[string]model.Executor{
		"port_scan":  exec.Port(errPortScanner{}, exec.PortQuery(policy.ExecutionPolicy{}, policy.PortOptions{})).WithOutputs(store),
		"http_probe": exec.HTTP(&capabilitytest.FakeHTTPProber{}, exec.HTTPQuery(policy.ExecutionPolicy{}, policy.HTTPOptions{})).WithOutputs(store),
	}
	ctx, stop := newSettleStack(t, store, execs, nil)
	defer stop()

	// Hot poll until the failed settle is observed; the same read must already
	// include the scan_failed event (the old status-first/event-second commit
	// order made this window flaky).
	deadline := time.Now().Add(30 * time.Second)
	settled := false
	for !settled {
		require.False(t, time.Now().After(deadline), "scan did not settle failed in time")
		v, err := readSchedSettleView(ctx, db, id)
		require.NoError(t, err)
		switch v.status {
		case string(model.ScanPending), string(model.ScanRunning):
			require.Zero(t, v.completed, "scan %s: scan_completed visible before the terminal status", id)
			require.Zero(t, v.failed, "scan %s: scan_failed visible before the terminal status", id)
		case string(model.ScanFailed):
			require.Equal(t, 1, v.failed, "failed settle must carry exactly one scan_failed")
			require.Zero(t, v.completed, "failed settle must never carry scan_completed")
			settled = true
		default:
			t.Fatalf("scan %s: unexpected status %q (completed=%d failed=%d)", id, v.status, v.completed, v.failed)
		}
	}

	sc, err := store.GetScan(ctx, id)
	require.NoError(t, err)
	require.Equal(t, model.ScanFailed, sc.Status)

	events, err := store.ListEvents(ctx, id, 0, 200)
	require.NoError(t, err)
	var terminal *model.ScanEvent
	maxSeq := int64(0)
	for _, ev := range events {
		require.NotEqual(t, scheduler.EvScanCompleted, ev.Type, "a failed scan must never carry scan_completed")
		if ev.Type == scheduler.EvScanFailed {
			require.Nil(t, terminal, "exactly one scan_failed event")
			terminal = ev
		}
		if ev.Seq > maxSeq {
			maxSeq = ev.Seq
		}
	}
	require.NotNil(t, terminal, "the scan_failed event must be present")
	require.Equal(t, maxSeq, terminal.Seq, "the scan_failed event must be the last of the run's events")
	require.Equal(t, string(model.ScanFailed), terminal.Payload["status"])
	require.NotEmpty(t, terminal.Payload["error"], "the failed settle payload must carry the required-failure error")
	errMsg, _ := terminal.Payload["error"].(string)
	require.Contains(t, errMsg, "required stages failed")
	require.EqualValues(t, sc.Progress.Findings, terminal.Payload["findings"])
	require.EqualValues(t, sc.Progress.Done, terminal.Payload["done"])
	require.EqualValues(t, sc.Progress.TotalJobs, terminal.Payload["total"])
}
