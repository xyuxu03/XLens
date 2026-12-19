package realtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

func testConfig(store Store) Config {
	cfg := DefaultConfig()
	cfg.Store = store
	cfg.ScanInterval = 15 * time.Millisecond
	cfg.PausedInterval = 40 * time.Millisecond
	cfg.ScopeInterval = 15 * time.Millisecond
	cfg.Heartbeat = time.Second
	cfg.ReplayTTL = 2 * time.Second
	cfg.Instance = "testinst"
	return cfg
}

func seedScan(f *fakeStore, id, project string, status model.ScanStatus) *model.Scan {
	sc := &model.Scan{
		ID: id, Seq: 1, ProjectID: project, TargetSetID: "ts", Pipeline: "dns",
		Status: status, CreatedAt: time.Now(),
		Policy:   json.RawMessage(`{"raw":"POLICY-SENTINEL"}`),
		Progress: model.ScanProgress{TotalJobs: 10, Done: 1},
	}
	f.addScan(sc)
	f.setStages(id, &model.Stage{ID: "st1", ScanID: id, Name: "resolve", Status: model.StageRunning, Ordinal: 1})
	return sc
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(2 * time.Millisecond)
	}
	return cond()
}

func drainFrame(t *testing.T, sub *Subscription, timeout time.Duration) Frame {
	t.Helper()
	var got Frame
	ok := waitUntil(t, timeout, func() bool {
		if f, has := sub.TryNext(); has {
			got = f
			return true
		}
		return false
	})
	require.True(t, ok, "timed out waiting for frame")
	return got
}

func drainEvent(t *testing.T, sub *Subscription, event string, timeout time.Duration) Frame {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if f, ok := sub.TryNext(); ok {
			if f.Event == event {
				return f
			}
		} else {
			time.Sleep(2 * time.Millisecond)
		}
	}
	t.Fatalf("timed out waiting for event %q", event)
	return Frame{}
}

func TestSubscriptionCoalescePriorityAndSlowClose(t *testing.T) {
	h := New(Config{MaxFrames: 4, MaxBytes: 4096})
	sub := newSubscription(h, ScanScope("s1"), "p", false)

	sub.enqueue(Frame{ID: "v1.testinst.1", Event: "changed", Data: encodeChanged("s1", []string{"stages"}, 10)}, false)
	sub.enqueue(Frame{ID: "v1.testinst.2", Event: "changed", Data: encodeChanged("s1", []string{"events", "stages"}, 12)}, false)
	require.Len(t, sub.queue, 1, "changed frames must coalesce")
	var changed changedData
	require.NoError(t, json.Unmarshal(sub.queue[0].Data, &changed))
	require.Equal(t, "v1.testinst.2", sub.queue[0].ID)
	require.Equal(t, []string{"events", "stages"}, changed.Resources)
	require.Equal(t, "12", changed.LatestEventSeq)

	sub.enqueue(Frame{ID: "v1.testinst.3", Event: "snapshot", Data: []byte(`{"v":1,"scan_id":"s1","status":"running"}`)}, false)
	sub.enqueue(Frame{ID: "v1.testinst.4", Event: "snapshot", Data: []byte(`{"v":1,"scan_id":"s1","status":"pausing"}`)}, false)
	require.Len(t, sub.queue, 2, "snapshots replace the pending snapshot")
	require.Equal(t, "v1.testinst.4", sub.queue[1].ID)

	// Fill the remaining slots with non-coalescing normal frames, then a
	// priority terminal frame must evict normal frames rather than block.
	for i := 0; i < 2; i++ {
		require.True(t, sub.enqueue(Frame{ID: "n" + string(rune('a'+i)), Event: "probe", Data: []byte(`{}`)}, false))
	}
	require.Len(t, sub.queue, 4)
	require.True(t, sub.enqueue(Frame{ID: "v1.testinst.9", Event: "terminal", Data: encodeTerminal("s1", model.ScanCompleted, 12)}, true))
	var terminal Frame
	found := false
	for i := 0; i < 20; i++ {
		f, ok := sub.TryNext()
		if !ok {
			break
		}
		if f.Event == "terminal" {
			terminal, found = f, true
		}
	}
	require.True(t, found, "priority terminal must survive queue pressure")
	require.Equal(t, "v1.testinst.9", terminal.ID)

	// Slow client: a normal frame that cannot fit closes the subscription.
	slowHub := New(Config{MaxFrames: 1, MaxBytes: 128})
	slow := newSubscription(slowHub, ScanScope("s2"), "p", false)
	require.True(t, slow.enqueue(Frame{Event: "probe", Data: []byte(`{}`)}, false))
	require.False(t, slow.enqueue(Frame{Event: "probe", Data: []byte(`{}`)}, false))
	require.True(t, slow.IsClosed())
	require.True(t, slow.Slow())
	_, ok := slow.TryNext()
	require.False(t, ok, "slow-close discards queued frames")
	select {
	case <-slow.Closed():
	default:
		t.Fatal("slow close must close Closed channel")
	}
}

func TestReplayCursorValidationAndReset(t *testing.T) {
	h := New(testConfig(newFakeStore()))
	scope := ScanScope("s1")
	f1 := h.RecordFrame(scope, "snapshot", []byte(`{"v":1,"n":1}`))
	f2 := h.RecordFrame(scope, "changed", []byte(`{"v":1,"n":2}`))
	f3 := h.RecordFrame(scope, "changed", []byte(`{"v":1,"n":3}`))

	resume := h.resumeLocked(scope, "")
	require.Equal(t, "no_cursor", resume.ResetReason)

	resume = h.resumeLocked(scope, "v1.other.1")
	require.Equal(t, "instance_changed", resume.ResetReason)

	resume = h.resumeLocked(scope, "garbage")
	require.Equal(t, "invalid_cursor", resume.ResetReason)

	resume = h.resumeLocked(scope, f1.ID)
	require.Empty(t, resume.ResetReason)
	require.Len(t, resume.Replay, 2)
	require.Equal(t, f2.ID, resume.Replay[0].ID)
	require.Equal(t, f3.ID, resume.Replay[1].ID)

	resume = h.resumeLocked(scope, f3.ID)
	require.Empty(t, resume.ResetReason)
	require.Empty(t, resume.Replay)

	resume = h.resumeLocked(ScanScope("unknown"), f3.ID)
	require.Equal(t, "cursor_expired", resume.ResetReason)

	// Expired ring entries force a reset.
	shortCfg := testConfig(newFakeStore())
	shortCfg.ReplayTTL = 20 * time.Millisecond
	short := New(shortCfg)
	old := short.RecordFrame(scope, "snapshot", []byte(`{"v":1}`))
	time.Sleep(40 * time.Millisecond)
	resume = short.resumeLocked(scope, old.ID)
	require.Equal(t, "cursor_expired", resume.ResetReason)
}

func TestReplayRingBounds(t *testing.T) {
	cfg := testConfig(newFakeStore())
	cfg.ReplayLimit = 3
	h := New(cfg)
	scope := ScanScope("s1")
	for i := 0; i < 6; i++ {
		h.RecordFrame(scope, "changed", []byte(`{"v":1}`))
	}
	h.mu.Lock()
	ring := h.rings[scope]
	require.NotNil(t, ring)
	require.LessOrEqual(t, len(ring.entries), 3)
	h.mu.Unlock()
}

func TestSubscribeScanReconcileSnapshotChangedTerminalRemoved(t *testing.T) {
	f := newFakeStore()
	f.addProject("p1")
	sc := seedScan(f, "s1", "p1", model.ScanRunning)
	hub := New(testConfig(f))
	defer func() { _ = hub.Shutdown(context.Background()) }()

	sub, resume, err := hub.SubscribeScan(ScanSubscribeOptions{
		SubscribeOptions: SubscribeOptions{Principal: "u1"},
		ScanID:           "s1",
		Baseline: &ScanBaseline{
			Scan: sc, Stages: []*model.Stage{{ID: "st1", ScanID: "s1", Name: "resolve", Status: model.StageRunning, Ordinal: 1}},
			LatestEventSeq: 0, SeqKnown: true,
		},
	})
	require.NoError(t, err)
	defer sub.Unsubscribe()
	require.Equal(t, "no_cursor", resume.ResetReason)
	require.Equal(t, 1, hub.ActiveSubscriptions())

	// Progress + stage + event changes produce snapshot and coalesced changed.
	f.updateScan("s1", func(s *model.Scan) {
		s.Progress = model.ScanProgress{TotalJobs: 10, Done: 4, Findings: 2}
	})
	f.setStages("s1", &model.Stage{ID: "st1", ScanID: "s1", Name: "resolve", Status: model.StageDone, Ordinal: 1, DoneJobs: 4})
	f.setSeq("s1", 42)
	hub.NotifyScanChanged("s1")

	snap := drainEvent(t, sub, "snapshot", time.Second)
	var snapData scanSnapshotData
	require.NoError(t, json.Unmarshal(snap.Data, &snapData))
	require.Equal(t, model.ScanRunning, snapData.Status)
	require.Equal(t, 4, snapData.Progress.Done)
	require.Contains(t, snapData.AllowedActions, "pause")
	require.Contains(t, snapData.AllowedActions, "cancel")
	require.NotContains(t, string(snap.Data), "POLICY-SENTINEL")

	changed := drainEvent(t, sub, "changed", time.Second)
	var cd changedData
	require.NoError(t, json.Unmarshal(changed.Data, &cd))
	require.Contains(t, cd.Resources, "stages")
	require.Contains(t, cd.Resources, "events")
	require.Contains(t, cd.Resources, "summary")
	require.Contains(t, cd.Resources, "results")
	require.Equal(t, "42", cd.LatestEventSeq)

	// Terminal status publishes snapshot + changed + terminal.
	f.updateScan("s1", func(s *model.Scan) {
		s.Status = model.ScanCompleted
		s.Progress = model.ScanProgress{TotalJobs: 10, Done: 10}
	})
	f.setSeq("s1", 43)
	hub.NotifyScanChanged("s1")
	terminalSnap := drainEvent(t, sub, "snapshot", time.Second)
	require.Equal(t, model.ScanCompleted, mustScanStatus(t, terminalSnap))
	var terminalSnapData scanSnapshotData
	require.NoError(t, json.Unmarshal(terminalSnap.Data, &terminalSnapData))
	require.Contains(t, terminalSnapData.AllowedActions, "restart")
	require.NotContains(t, terminalSnapData.AllowedActions, "pause")
	term := drainEvent(t, sub, "terminal", time.Second)
	var td terminalData
	require.NoError(t, json.Unmarshal(term.Data, &td))
	require.Equal(t, model.ScanCompleted, td.Status)
	require.Equal(t, "43", td.LatestEventSeq)

	sub.Unsubscribe()
	require.Equal(t, 0, hub.ActiveSubscriptions())

	// Deleted scan publishes removed on an active subscription.
	sc2 := seedScan(f, "s2", "p1", model.ScanPending)
	sub2, _, err := hub.SubscribeScan(ScanSubscribeOptions{
		SubscribeOptions: SubscribeOptions{Principal: "u1"},
		ScanID:           "s2",
		Baseline:         &ScanBaseline{Scan: sc2, SeqKnown: true},
	})
	require.NoError(t, err)
	defer sub2.Unsubscribe()
	f.removeScan("s2")
	hub.NotifyScanChanged("s2")
	removed := drainEvent(t, sub2, "removed", time.Second)
	var rd removedData
	require.NoError(t, json.Unmarshal(removed.Data, &rd))
	require.Equal(t, "s2", rd.ScanID)
	require.True(t, waitUntil(t, time.Second, func() bool { return hub.ActiveSubscriptions() == 1 }))
}

func mustScanStatus(t *testing.T, f Frame) model.ScanStatus {
	t.Helper()
	var data scanSnapshotData
	require.NoError(t, json.Unmarshal(f.Data, &data))
	return data.Status
}

func TestReconcileReadErrorDoesNotPoison(t *testing.T) {
	f := newFakeStore()
	f.addProject("p1")
	sc := seedScan(f, "s1", "p1", model.ScanRunning)
	hub := New(testConfig(f))
	defer func() { _ = hub.Shutdown(context.Background()) }()
	sub, _, err := hub.SubscribeScan(ScanSubscribeOptions{
		SubscribeOptions: SubscribeOptions{Principal: "u1"},
		ScanID:           "s1",
		Baseline:         &ScanBaseline{Scan: sc, SeqKnown: true},
	})
	require.NoError(t, err)
	defer sub.Unsubscribe()

	f.mu.Lock()
	f.getScanErr = errFakeBoom
	f.mu.Unlock()
	time.Sleep(60 * time.Millisecond)
	_, has := sub.TryNext()
	require.False(t, has, "DB read errors must not publish error frames")

	f.mu.Lock()
	f.getScanErr = nil
	f.mu.Unlock()
	f.updateScan("s1", func(s *model.Scan) {
		s.Progress = model.ScanProgress{TotalJobs: 10, Done: 7}
	})
	hub.NotifyScanChanged("s1")
	snap := drainEvent(t, sub, "snapshot", time.Second)
	require.Equal(t, model.ScanRunning, mustScanStatus(t, snap))
}

func TestHubCapacityRevokeAndShutdown(t *testing.T) {
	f := newFakeStore()
	f.addProject("p1")
	sc := seedScan(f, "s1", "p1", model.ScanRunning)
	cfg := testConfig(f)
	cfg.MaxPerPrincipal = 1
	cfg.MaxGlobal = 2
	hub := New(cfg)

	_, _, err := hub.SubscribeScan(ScanSubscribeOptions{SubscribeOptions: SubscribeOptions{Principal: "a"}, ScanID: "s1", Baseline: &ScanBaseline{Scan: sc, SeqKnown: true}})
	require.NoError(t, err)
	_, _, err = hub.SubscribeScan(ScanSubscribeOptions{SubscribeOptions: SubscribeOptions{Principal: "a"}, ScanID: "s1", Baseline: &ScanBaseline{Scan: sc, SeqKnown: true}})
	require.ErrorIs(t, err, ErrCapacity, "per-principal cap")

	subB, _, err := hub.SubscribeScan(ScanSubscribeOptions{SubscribeOptions: SubscribeOptions{Principal: "b"}, ScanID: "s1", Baseline: &ScanBaseline{Scan: sc, SeqKnown: true}})
	require.NoError(t, err)
	_, _, err = hub.SubscribeScope(ScopeSubscribeOptions{SubscribeOptions: SubscribeOptions{Principal: "c"}, Scope: ProjectScope("p1")})
	require.ErrorIs(t, err, ErrCapacity, "global cap")

	require.Equal(t, 1, hub.Revoke("b"))
	frame := drainFrame(t, subB, time.Second)
	require.Equal(t, "access_revoked", frame.Event)
	require.True(t, subB.IsClosed())
	require.Equal(t, 1, hub.ActiveSubscriptions(), "revoked subscription capacity is released")

	// Shutdown delivers draining, closes subscriptions, clears maps, is
	// idempotent and returns promptly.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, hub.Shutdown(ctx))
	require.Equal(t, 0, hub.ActiveSubscriptions())
	require.NoError(t, hub.Shutdown(ctx), "second shutdown is idempotent")
	_, _, err = hub.SubscribeScope(ScopeSubscribeOptions{SubscribeOptions: SubscribeOptions{Principal: "a"}, Scope: GlobalScope()})
	require.ErrorIs(t, err, ErrShuttingDown)
}

func TestShutdownDeliversDrainingToSubscriber(t *testing.T) {
	f := newFakeStore()
	f.addProject("p1")
	sc := seedScan(f, "s1", "p1", model.ScanRunning)
	hub := New(testConfig(f))
	sub, _, err := hub.SubscribeScan(ScanSubscribeOptions{SubscribeOptions: SubscribeOptions{Principal: "a"}, ScanID: "s1", Baseline: &ScanBaseline{Scan: sc, SeqKnown: true}})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, hub.Shutdown(ctx))
	frame := drainFrame(t, sub, time.Second)
	require.Equal(t, "draining", frame.Event)
	require.Contains(t, string(frame.Data), "server_shutdown")
	require.True(t, sub.IsClosed())
}

func TestScopeReconcileChangedRemovedAndNoSecretLeak(t *testing.T) {
	f := newFakeStore()
	f.addProject("p1")
	seedScan(f, "s1", "p1", model.ScanRunning)
	hub := New(testConfig(f))
	defer func() { _ = hub.Shutdown(context.Background()) }()

	scope := ProjectScope("p1")
	baseline, err := hub.ReadScopeBaseline(context.Background(), scope)
	require.NoError(t, err)
	sub, resume, err := hub.SubscribeScope(ScopeSubscribeOptions{
		SubscribeOptions: SubscribeOptions{Principal: "u1"},
		Scope:            scope, Baseline: baseline,
	})
	require.NoError(t, err)
	defer sub.Unsubscribe()
	require.Equal(t, "no_cursor", resume.ResetReason)

	f.addScan(&model.Scan{
		ID: "s2", Seq: 2, ProjectID: "p1", Pipeline: "web", Status: model.ScanPending,
		Policy: json.RawMessage(`{"token":"SCOPE-SECRET-SENTINEL"}`), CreatedAt: time.Now().Add(time.Second),
	})
	hub.NotifyScopeChanged("p1")
	frame := drainEvent(t, sub, "scope_changed", time.Second)
	require.Contains(t, string(frame.Data), `"created"`)
	require.Contains(t, string(frame.Data), `"s2"`)
	require.NotContains(t, string(frame.Data), "SCOPE-SECRET-SENTINEL")
	require.NotContains(t, string(frame.Data), "policy")

	// Project deletion sends removed.
	f.removeProject("p1")
	hub.NotifyScopeChanged("p1")
	removed := drainEvent(t, sub, "removed", time.Second)
	var sr scopeRemovedData
	require.NoError(t, json.Unmarshal(removed.Data, &sr))
	require.Equal(t, "p1", sr.ProjectID)
	require.True(t, sr.Removed)
}
