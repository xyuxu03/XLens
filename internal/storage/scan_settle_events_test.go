package storage_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// ---------------------------------------------------------------------------
// SettleScanWithEvents: the terminal status and its scan_completed /
// scan_failed event must become visible in the SAME commit.
// ---------------------------------------------------------------------------

// settleView is ONE single-statement snapshot of a scan's terminal
// transition: status and terminal-event counts come from the same read, so a
// mismatch observed through it is a real commit-atomicity violation and not a
// two-query race of the reader.
type settleView struct {
	status    string
	completed int
	failed    int
}

func readSettleView(ctx context.Context, db *sql.DB, scanID string) (settleView, error) {
	var v settleView
	err := db.QueryRowContext(ctx, `
SELECT s.status,
       (SELECT COUNT(*) FROM scan_event e WHERE e.scan_id = s.id AND e.type = 'scan_completed'),
       (SELECT COUNT(*) FROM scan_event e WHERE e.scan_id = s.id AND e.type = 'scan_failed')
FROM scan s WHERE s.id = $1`, scanID).Scan(&v.status, &v.completed, &v.failed)
	return v, err
}

// seedSettleScan creates a project + target set (with one expanded target so
// the settle's target-state write is observable) + a running scan. It returns
// the target set id.
func seedSettleScan(t *testing.T, store *storage.Store, scanID string) string {
	t.Helper()
	ctx := context.Background()
	tsID := "ts-" + scanID
	require.NoError(t, store.CreateTargetSet(ctx, &model.TargetSet{
		ID: tsID, ProjectID: "p1", Name: scanID, Origin: "inline", Count: 1, CreatedAt: time.Now().UTC(),
	}, []*model.Target{
		{ID: scanID + "-t1", TargetSetID: tsID, Seq: 1, Type: model.TargetIP, Value: "203.0.113.1", State: model.TargetStateExpanded},
	}))
	require.NoError(t, store.CreateScan(ctx, &model.Scan{
		ID: scanID, ProjectID: "p1", TargetSetID: tsID, Pipeline: "test", Status: model.ScanRunning, CreatedAt: time.Now().UTC(),
	}))
	return tsID
}

// settleTerminalEvent builds the scheduler-shaped terminal event for a
// settle: the payload mirrors evaluate.go's final values.
func settleTerminalEvent(scanID string, status model.ScanStatus, errMsg string, p model.ScanProgress) *model.ScanEvent {
	payload := map[string]any{
		"status":   string(status),
		"findings": p.Findings,
		"done":     p.Done,
		"failed":   p.Failed,
		"dead":     p.Dead,
		"total":    p.TotalJobs,
	}
	typ := "scan_completed"
	if status == model.ScanFailed {
		typ = "scan_failed"
		payload["error"] = errMsg
	}
	return &model.ScanEvent{ScanID: scanID, Type: typ, Payload: payload, CreatedAt: time.Now().UTC()}
}

func targetState(t *testing.T, db *sql.DB, targetID string) string {
	t.Helper()
	var state string
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT state FROM target WHERE id = $1`, targetID).Scan(&state))
	return state
}

// TestSettleScanWithEventsVisibleTogetherUnderHighFrequencyPolling is the
// regression test for the production read-consistency window: the old settle
// committed the terminal status first and appended scan_completed/scan_failed
// in a SEPARATE transaction, so a hot polling reader could observe a terminal
// scan whose terminal event was not visible yet (and vice versa).
//
// No sleep is involved: pollers spin until they see the terminal state — with
// the same-transaction settle that observation is guaranteed to include the
// event, and the single-statement snapshot makes both directions observable:
//   - status running        → zero terminal events,
//   - status completed/failed → exactly that one terminal event.
//
// 25 settle rounds × 4 concurrent pollers keep well above the requested
// observation count of 20 while exercising the commit window repeatedly.
func TestSettleScanWithEventsVisibleTogetherUnderHighFrequencyPolling(t *testing.T) {
	store, db := storagetest.OpenWithDB(t)
	ctx := context.Background()
	storagetest.SeedProject(t, store, "p1")

	const (
		iterations = 25
		pollers    = 4
		timeout    = 30 * time.Second
	)

	for i := 0; i < iterations; i++ {
		scanID := fmt.Sprintf("sc-settle-%02d", i)
		tsID := seedSettleScan(t, store, scanID)
		// Non-terminal events are expected around settlement; the invariant
		// only constrains the terminal pair.
		_, err := store.AppendEvent(ctx, &model.ScanEvent{ScanID: scanID, Type: "scan_started", Payload: map[string]any{"pipeline": "test"}, CreatedAt: time.Now().UTC()})
		require.NoError(t, err)
		_, err = store.AppendEvent(ctx, &model.ScanEvent{ScanID: scanID, Type: "asset_discovered", Payload: map[string]any{"value": "x"}, CreatedAt: time.Now().UTC()})
		require.NoError(t, err)

		status, errMsg := model.ScanCompleted, ""
		if i%2 == 1 {
			// Odd rounds drive the failure settlement: scan_failed must be
			// the one visible terminal event, never scan_completed.
			status, errMsg = model.ScanFailed, "one or more required stages failed or were cancelled"
		}
		progress := model.ScanProgress{TotalJobs: 5, Done: 4, Failed: 1, Findings: 9 + i}

		var (
			mu         sync.Mutex
			violations []string
			sightings  int
			wg         sync.WaitGroup
		)
		observe := func(format string, args ...any) {
			mu.Lock()
			violations = append(violations, fmt.Sprintf(format, args...))
			mu.Unlock()
		}
		for p := 0; p < pollers; p++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				cut := time.Now().Add(timeout)
				for {
					v, err := readSettleView(ctx, db, scanID)
					if err != nil {
						observe("poll read: %v", err)
						return
					}
					switch v.status {
					case string(model.ScanRunning):
						if v.completed != 0 || v.failed != 0 {
							observe("scan %s: terminal event visible before the terminal status (completed=%d failed=%d)",
								scanID, v.completed, v.failed)
							return
						}
					case string(model.ScanCompleted):
						if v.completed != 1 || v.failed != 0 {
							observe("scan %s: completed status without exactly one scan_completed event (completed=%d failed=%d)",
								scanID, v.completed, v.failed)
							return
						}
						mu.Lock()
						sightings++
						mu.Unlock()
						return
					case string(model.ScanFailed):
						if v.failed != 1 || v.completed != 0 {
							observe("scan %s: failed status without exactly one scan_failed event (completed=%d failed=%d)",
								scanID, v.completed, v.failed)
							return
						}
						mu.Lock()
						sightings++
						mu.Unlock()
						return
					default:
						observe("scan %s: unexpected status %q", scanID, v.status)
						return
					}
					if time.Now().After(cut) {
						observe("scan %s: no terminal state within %s", scanID, timeout)
						return
					}
				}
			}()
		}

		settled, final, err := store.SettleScanWithEvents(ctx, scanID, tsID, model.ScanRunning, status, errMsg,
			progress, []*model.ScanEvent{settleTerminalEvent(scanID, status, errMsg, progress)})
		require.NoError(t, err)
		require.True(t, settled, "iteration %d: this call must win the settle CAS", i)
		require.Equal(t, progress, final)

		wg.Wait()
		require.Empty(t, violations, "iteration %d", i)
		require.Equal(t, pollers, sightings, "iteration %d: every poller must have observed the terminal transition", i)
	}
}

// TestSettleScanWithEventsRollsBackWhenEventAppendFails pins the second half
// of the contract: when ANY event append fails inside the settle transaction,
// the whole settlement rolls back — status, error, progress and target state
// are untouched, and no half event group survives — so the next scheduler pass
// retries instead of leaving a terminal scan without its event.
func TestSettleScanWithEventsRollsBackWhenEventAppendFails(t *testing.T) {
	store, db := storagetest.OpenWithDB(t)
	ctx := context.Background()
	storagetest.SeedProject(t, store, "p1")

	scanID := "sc-settle-rollback"
	tsID := seedSettleScan(t, store, scanID)
	preProgress := model.ScanProgress{TotalJobs: 7, Done: 2, Findings: 3}
	require.NoError(t, store.UpdateScanProgress(ctx, scanID, preProgress))
	wantProgress := model.ScanProgress{TotalJobs: 7, Done: 6, Failed: 1, Findings: 8}

	// The first event is valid; the second violates scan_event's scan FK, so
	// the append fails AFTER the status/target/progress writes — everything
	// written in the transaction must disappear with it.
	good := settleTerminalEvent(scanID, model.ScanCompleted, "", wantProgress)
	bad := &model.ScanEvent{ScanID: "no-such-scan", Type: "scan_completed", Payload: map[string]any{}, CreatedAt: time.Now().UTC()}
	settled, final, err := store.SettleScanWithEvents(ctx, scanID, tsID, model.ScanRunning, model.ScanCompleted, "",
		wantProgress, []*model.ScanEvent{good, bad})
	require.Error(t, err)
	require.False(t, settled)
	require.Equal(t, wantProgress, final, "a failed settle reports the caller's snapshot, not a committed one")

	sc, err := store.GetScan(ctx, scanID)
	require.NoError(t, err)
	require.Equal(t, model.ScanRunning, sc.Status, "status must be untouched by the rolled-back settle")
	require.Equal(t, preProgress, sc.Progress, "progress must be untouched by the rolled-back settle")
	require.Empty(t, sc.Error)
	require.Equal(t, model.TargetStateExpanded, targetState(t, db, scanID+"-t1"), "target state must be untouched")

	v, err := readSettleView(ctx, db, scanID)
	require.NoError(t, err)
	require.Equal(t, string(model.ScanRunning), v.status)
	require.Zero(t, v.completed, "the valid terminal event must roll back with the failed one")
	require.Zero(t, v.failed)

	// Recovery: settling again without the poison event succeeds and the
	// terminal pair becomes visible atomically.
	settled, final, err = store.SettleScanWithEvents(ctx, scanID, tsID, model.ScanRunning, model.ScanCompleted, "",
		wantProgress, []*model.ScanEvent{settleTerminalEvent(scanID, model.ScanCompleted, "", wantProgress)})
	require.NoError(t, err)
	require.True(t, settled)
	require.Equal(t, wantProgress, final)

	sc, err = store.GetScan(ctx, scanID)
	require.NoError(t, err)
	require.Equal(t, model.ScanCompleted, sc.Status)
	require.Equal(t, wantProgress, sc.Progress)
	require.Equal(t, model.TargetStateDone, targetState(t, db, scanID+"-t1"))
	v, err = readSettleView(ctx, db, scanID)
	require.NoError(t, err)
	require.Equal(t, string(model.ScanCompleted), v.status)
	require.Equal(t, 1, v.completed)
	require.Zero(t, v.failed)
}

// TestSettleScanWithEventsLoserAppendsNoEvent pins the double-settle guard: a
// call that loses the status CAS appends NOTHING, so racing passes (sequential
// or truly concurrent) never double-emit the terminal event.
func TestSettleScanWithEventsLoserAppendsNoEvent(t *testing.T) {
	store, db := storagetest.OpenWithDB(t)
	ctx := context.Background()
	storagetest.SeedProject(t, store, "p1")

	t.Run("sequential loser", func(t *testing.T) {
		scanID := "sc-settle-loser-seq"
		tsID := seedSettleScan(t, store, scanID)
		progress := model.ScanProgress{TotalJobs: 3, Done: 3, Findings: 5}
		ev := settleTerminalEvent(scanID, model.ScanCompleted, "", progress)

		settled, _, err := store.SettleScanWithEvents(ctx, scanID, tsID, model.ScanRunning, model.ScanCompleted, "",
			progress, []*model.ScanEvent{ev})
		require.NoError(t, err)
		require.True(t, settled)

		// The racing pass carries the same settled(event) expectation; the
		// CAS must swallow it instead of duplicating the event.
		settled, final, err := store.SettleScanWithEvents(ctx, scanID, tsID, model.ScanRunning, model.ScanCompleted, "",
			progress, []*model.ScanEvent{settleTerminalEvent(scanID, model.ScanCompleted, "", progress)})
		require.NoError(t, err)
		require.False(t, settled, "the second pass must lose the CAS")
		require.Equal(t, progress, final, "the loser reads back the winner's stored progress")

		v, err := readSettleView(ctx, db, scanID)
		require.NoError(t, err)
		require.Equal(t, 1, v.completed, "exactly one terminal event despite two passes")
		require.Zero(t, v.failed)
	})

	t.Run("concurrent settlers", func(t *testing.T) {
		scanID := "sc-settle-loser-conc"
		tsID := seedSettleScan(t, store, scanID)
		progress := model.ScanProgress{TotalJobs: 2, Done: 2, Findings: 2}

		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			settled []bool
			errs    []error
		)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ok, _, err := store.SettleScanWithEvents(ctx, scanID, tsID, model.ScanRunning, model.ScanCompleted, "",
					progress, []*model.ScanEvent{settleTerminalEvent(scanID, model.ScanCompleted, "", progress)})
				mu.Lock()
				settled = append(settled, ok)
				errs = append(errs, err)
				mu.Unlock()
			}()
		}
		wg.Wait()

		require.Equal(t, 2, len(settled))
		for _, err := range errs {
			require.NoError(t, err)
		}
		require.Equal(t, 1, countTrue(settled), "exactly one concurrent settler must win")

		v, err := readSettleView(ctx, db, scanID)
		require.NoError(t, err)
		require.Equal(t, string(model.ScanCompleted), v.status)
		require.Equal(t, 1, v.completed, "concurrent settlers must not double-emit")
		require.Zero(t, v.failed)
	})
}

func countTrue(vals []bool) int {
	n := 0
	for _, v := range vals {
		if v {
			n++
		}
	}
	return n
}

// TestSettleScanWithEventsTerminalParityPayloadAndOrder pins the event
// contract of a settled scan: completed carries exactly one scan_completed and
// no scan_failed, failed carries exactly one scan_failed and no scan_completed
// (other event types are allowed and untouched), the payload mirrors the final
// progress snapshot, and the terminal event's seq is AFTER every other event of
// the run (it is appended last inside the settle commit).
func TestSettleScanWithEventsTerminalParityPayloadAndOrder(t *testing.T) {
	store, _ := storagetest.OpenWithDB(t)
	ctx := context.Background()
	storagetest.SeedProject(t, store, "p1")

	for _, tc := range []struct {
		status model.ScanStatus
		errMsg string
	}{
		{status: model.ScanCompleted, errMsg: ""},
		{status: model.ScanFailed, errMsg: "one or more required stages failed or were cancelled"},
	} {
		scanID := "sc-parity-" + string(tc.status)
		tsID := seedSettleScan(t, store, scanID)
		// Non-terminal events around the settlement must survive untouched.
		_, err := store.AppendEvent(ctx, &model.ScanEvent{ScanID: scanID, Type: "scan_started", Payload: map[string]any{"pipeline": "test"}, CreatedAt: time.Now().UTC()})
		require.NoError(t, err)
		_, err = store.AppendEvent(ctx, &model.ScanEvent{ScanID: scanID, Type: "stage_done", Payload: map[string]any{"stage": "port"}, CreatedAt: time.Now().UTC()})
		require.NoError(t, err)

		progress := model.ScanProgress{TotalJobs: 4, Done: 3, Failed: 1, Dead: 0, Findings: 6}
		settled, final, err := store.SettleScanWithEvents(ctx, scanID, tsID, model.ScanRunning, tc.status, tc.errMsg,
			progress, []*model.ScanEvent{settleTerminalEvent(scanID, tc.status, tc.errMsg, progress)})
		require.NoError(t, err)
		require.True(t, settled)
		require.Equal(t, progress, final)

		events, err := store.ListEvents(ctx, scanID, 0, 200)
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(events), 3, "seeded non-terminal events must survive")

		wantType, wrongType := "scan_completed", "scan_failed"
		if tc.status == model.ScanFailed {
			wantType, wrongType = "scan_failed", "scan_completed"
		}
		var terminal *model.ScanEvent
		maxSeq := int64(0)
		for _, ev := range events {
			require.NotEqual(t, wrongType, ev.Type, "a %s scan must never carry %s", tc.status, wrongType)
			if ev.Type == wantType {
				require.Nil(t, terminal, "exactly one %s event", wantType)
				terminal = ev
			}
			if ev.Seq > maxSeq {
				maxSeq = ev.Seq
			}
		}
		require.NotNil(t, terminal, "the %s event must be present", wantType)
		require.Equal(t, maxSeq, terminal.Seq, "the terminal event must be the last of the run's events")

		payload := terminal.Payload
		require.Equal(t, string(tc.status), payload["status"])
		require.EqualValues(t, progress.Findings, payload["findings"])
		require.EqualValues(t, progress.Done, payload["done"])
		require.EqualValues(t, progress.Failed, payload["failed"])
		require.EqualValues(t, progress.Dead, payload["dead"])
		require.EqualValues(t, progress.TotalJobs, payload["total"])
		if tc.status == model.ScanFailed {
			require.Equal(t, tc.errMsg, payload["error"])
		} else {
			require.NotContains(t, payload, "error")
		}
	}
}
