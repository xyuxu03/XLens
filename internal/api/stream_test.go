package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/realtime"
)

// ---------------------------------------------------------------------------
// In-memory narrow read store (no PostgreSQL dependency)
// ---------------------------------------------------------------------------

type streamFakeStore struct {
	mu        sync.Mutex
	projects  map[string]*asset.Project
	scans     map[string]*model.Scan
	stages    map[string][]*model.Stage
	eventsSeq map[string]int64
}

func newStreamFakeStore() *streamFakeStore {
	return &streamFakeStore{
		projects:  make(map[string]*asset.Project),
		scans:     make(map[string]*model.Scan),
		stages:    make(map[string][]*model.Stage),
		eventsSeq: make(map[string]int64),
	}
}

func (f *streamFakeStore) addProject(id string, seq int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.projects[id] = &asset.Project{ID: id, Name: id, Seq: seq, CreatedAt: time.Now()}
}

func (f *streamFakeStore) addScan(sc *model.Scan) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := *sc
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	f.scans[c.ID] = &c
}

func (f *streamFakeStore) mutateScan(id string, fn func(*model.Scan)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sc := f.scans[id]; sc != nil {
		fn(sc)
	}
}

func (f *streamFakeStore) GetScan(_ context.Context, id string) (*model.Scan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sc := f.scans[id]
	if sc == nil {
		return nil, model.ErrNotFound
	}
	c := *sc
	return &c, nil
}

func (f *streamFakeStore) GetScanBySeq(_ context.Context, seq int) (*model.Scan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, sc := range f.scans {
		if sc.Seq == seq {
			c := *sc
			return &c, nil
		}
	}
	return nil, model.ErrNotFound
}

func (f *streamFakeStore) ListStages(_ context.Context, scanID string) ([]*model.Stage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	src := f.stages[scanID]
	out := make([]*model.Stage, len(src))
	for i, st := range src {
		if st != nil {
			c := *st
			out[i] = &c
		}
	}
	return out, nil
}

func (f *streamFakeStore) ListScans(_ context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*model.Scan, 0, len(f.scans))
	for _, sc := range f.scans {
		if q.ProjectID != "" && sc.ProjectID != q.ProjectID {
			continue
		}
		c := *sc
		out = append(out, &c)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (f *streamFakeStore) CountScans(ctx context.Context, q model.ScanQuery) (int, error) {
	items, err := f.ListScans(ctx, q)
	return len(items), err
}

func (f *streamFakeStore) LatestScanEventSeq(_ context.Context, scanID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.eventsSeq[scanID], nil
}

func (f *streamFakeStore) GetProject(_ context.Context, id string) (*asset.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.projects[id]
	if p == nil {
		return nil, model.ErrNotFound
	}
	c := *p
	return &c, nil
}

func (f *streamFakeStore) GetProjectBySeq(_ context.Context, seq int) (*asset.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.projects {
		if p.Seq == seq {
			c := *p
			return &c, nil
		}
	}
	return nil, model.ErrNotFound
}

func (f *streamFakeStore) ListProjects(_ context.Context) ([]*asset.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*asset.Project, 0, len(f.projects))
	for _, p := range f.projects {
		c := *p
		out = append(out, &c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (f *streamFakeStore) ScanStatusCounts(ctx context.Context, projectID string) (map[string]int, error) {
	items, err := f.ListScans(ctx, model.ScanQuery{ProjectID: projectID})
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, sc := range items {
		out[string(sc.Status)]++
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// SSE test client helpers
// ---------------------------------------------------------------------------

type sseEvent struct {
	Event string
	ID    string
	Data  string
}

type sseItem struct {
	Event   sseEvent
	Comment string
}

type sseConn struct {
	resp   *http.Response
	cancel context.CancelFunc
	items  chan sseItem
	done   chan struct{}
}

func openSSE(t *testing.T, url string, headers map[string]string) *sseConn {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	require.NoError(t, err)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	conn := &sseConn{resp: resp, cancel: cancel, items: make(chan sseItem, 32), done: make(chan struct{})}
	go func() {
		defer close(conn.done)
		defer close(conn.items)
		reader := bufio.NewReader(resp.Body)
		var ev sseEvent
		var comments []string
		hasContent := false
		flush := func() {
			if !hasContent {
				return
			}
			if ev.Event != "" || ev.ID != "" || ev.Data != "" {
				conn.items <- sseItem{Event: ev}
			} else if len(comments) > 0 {
				conn.items <- sseItem{Comment: strings.Join(comments, "\n")}
			}
			ev = sseEvent{}
			comments = nil
			hasContent = false
		}
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				flush()
				return
			}
			line = strings.TrimSuffix(line, "\n")
			line = strings.TrimSuffix(line, "\r")
			if line == "" {
				flush()
				continue
			}
			if strings.HasPrefix(line, ":") {
				comments = append(comments, strings.TrimSpace(strings.TrimPrefix(line, ":")))
				hasContent = true
				continue
			}
			hasContent = true
			switch {
			case strings.HasPrefix(line, "event:"):
				ev.Event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "id:"):
				ev.ID = strings.TrimSpace(strings.TrimPrefix(line, "id:"))
			case strings.HasPrefix(line, "data:"):
				v := strings.TrimPrefix(line, "data:")
				v = strings.TrimPrefix(v, " ")
				if ev.Data != "" {
					ev.Data += "\n" + v
				} else {
					ev.Data = v
				}
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		_ = resp.Body.Close()
		select {
		case <-conn.done:
		case <-time.After(time.Second):
		}
	})
	return conn
}

func (c *sseConn) nextEvent(t *testing.T, timeout time.Duration) (sseEvent, bool) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case item, ok := <-c.items:
			if !ok {
				return sseEvent{}, false
			}
			if item.Comment != "" {
				continue
			}
			return item.Event, true
		case <-deadline:
			return sseEvent{}, false
		}
	}
}

func (c *sseConn) mustEvent(t *testing.T, timeout time.Duration) sseEvent {
	t.Helper()
	ev, ok := c.nextEvent(t, timeout)
	require.True(t, ok, "timed out waiting for SSE event")
	return ev
}

func (c *sseConn) waitHeartbeat(t *testing.T, timeout time.Duration) bool {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case item, ok := <-c.items:
			if !ok {
				return false
			}
			if item.Comment != "" {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

func (c *sseConn) close() {
	c.cancel()
	_ = c.resp.Body.Close()
	select {
	case <-c.done:
	case <-time.After(time.Second):
	}
}

// expectSnapshotHandshake consumes ready, the optional reset control frame,
// and returns the first snapshot/scope_changed frame.
func expectSnapshotHandshake(t *testing.T, conn *sseConn, event string) sseEvent {
	t.Helper()
	require.Equal(t, "ready", conn.mustEvent(t, time.Second).Event)
	if ev, ok := conn.nextEvent(t, time.Second); ok {
		if ev.Event == "reset" {
			require.Contains(t, ev.Data, "no_cursor")
			ev = conn.mustEvent(t, time.Second)
		}
		require.Equal(t, event, ev.Event)
		return ev
	}
	t.Fatalf("timed out waiting for %s", event)
	return sseEvent{}
}

func newStreamServer(t *testing.T, hub *realtime.Hub) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := &Router{svc: &service.Services{Realtime: hub}}
	engine := gin.New()
	engine.GET("/api/v1/scans/:id/stream", router.scanStream)
	engine.GET("/api/v1/events/stream", router.eventsStream)
	engine.GET("/api/v1/capabilities", router.listCapabilities)
	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)
	return srv
}

func newAPIStreamHub(t *testing.T, store realtime.Store, mutate func(*realtime.Config)) *realtime.Hub {
	t.Helper()
	cfg := realtime.DefaultConfig()
	cfg.Store = store
	cfg.ScanInterval = 20 * time.Millisecond
	cfg.PausedInterval = 50 * time.Millisecond
	cfg.ScopeInterval = 20 * time.Millisecond
	cfg.Heartbeat = 80 * time.Millisecond
	cfg.WriteTimeout = 2 * time.Second
	cfg.ReplayTTL = 2 * time.Second
	cfg.Instance = "apitest"
	if mutate != nil {
		mutate(&cfg)
	}
	hub := realtime.New(cfg)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = hub.Shutdown(ctx)
	})
	return hub
}

func waitActive(t *testing.T, hub *realtime.Hub, want int) bool {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if hub.ActiveSubscriptions() == want {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return hub.ActiveSubscriptions() == want
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestScanStreamHandshakeSnapshotAndHeartbeat(t *testing.T) {
	f := newStreamFakeStore()
	f.addProject("p1", 1)
	f.addScan(&model.Scan{
		ID: "s1", Seq: 3, ProjectID: "p1", Pipeline: "dns", Status: model.ScanRunning,
		Progress: model.ScanProgress{TotalJobs: 10, Done: 3},
		Policy:   json.RawMessage(`{"secret":"POLICY-SENTINEL"}`), CreatedAt: time.Now(),
	})
	hub := newAPIStreamHub(t, f, func(c *realtime.Config) {
		c.Heartbeat = 30 * time.Millisecond
		c.ScanInterval = time.Second
	})
	srv := newStreamServer(t, hub)

	conn := openSSE(t, srv.URL+"/api/v1/scans/s1/stream", nil)
	require.Equal(t, http.StatusOK, conn.resp.StatusCode)
	require.Equal(t, "text/event-stream; charset=utf-8", conn.resp.Header.Get("Content-Type"))
	require.Equal(t, "no-cache, no-store, no-transform", conn.resp.Header.Get("Cache-Control"))
	require.Equal(t, "no", conn.resp.Header.Get("X-Accel-Buffering"))
	require.Equal(t, "keep-alive", conn.resp.Header.Get("Connection"))

	ready := conn.mustEvent(t, time.Second)
	require.Equal(t, "ready", ready.Event)
	var readyData map[string]any
	require.NoError(t, json.Unmarshal([]byte(ready.Data), &readyData))
	require.Equal(t, float64(1), readyData["stream_version"])
	require.Equal(t, "apitest", readyData["instance"])
	require.Equal(t, true, readyData["resumable"])
	require.Equal(t, float64(30), readyData["heartbeat_ms"])
	require.Equal(t, "scan", readyData["scope"])
	require.Equal(t, "s1", readyData["scan_id"])
	reset := conn.mustEvent(t, time.Second)
	require.Equal(t, "reset", reset.Event)
	require.Contains(t, reset.Data, "no_cursor")

	snap := conn.mustEvent(t, time.Second)
	require.Equal(t, "snapshot", snap.Event)
	require.NotEmpty(t, snap.ID)
	require.True(t, strings.HasPrefix(snap.ID, "v1.apitest."))
	var snapData map[string]any
	require.NoError(t, json.Unmarshal([]byte(snap.Data), &snapData))
	require.Equal(t, "s1", snapData["scan_id"])
	require.Equal(t, "running", snapData["status"])
	require.Equal(t, float64(3), snapData["progress"].(map[string]any)["done"])
	require.NotContains(t, snap.Data, "POLICY-SENTINEL")
	require.NotContains(t, snap.Data, "policy")
	require.NotContains(t, snap.Data, "targets")

	require.True(t, conn.waitHeartbeat(t, 500*time.Millisecond), "heartbeat comment should arrive on schedule")
	conn.close()
	require.True(t, waitActive(t, hub, 0), "disconnect must release the subscription")
}

func TestScanStreamSeqAndInitialTerminal(t *testing.T) {
	f := newStreamFakeStore()
	f.addProject("p1", 1)
	f.addScan(&model.Scan{
		ID: "s_term", Seq: 9, ProjectID: "p1", Pipeline: "dns", Status: model.ScanCompleted,
		Progress: model.ScanProgress{TotalJobs: 2, Done: 2}, CreatedAt: time.Now(),
	})
	hub := newAPIStreamHub(t, f, nil)
	srv := newStreamServer(t, hub)

	conn := openSSE(t, srv.URL+"/api/v1/scans/9/stream", nil)
	snap := expectSnapshotHandshake(t, conn, "snapshot")
	require.Contains(t, snap.Data, `"status":"completed"`)
	term := conn.mustEvent(t, time.Second)
	require.Equal(t, "terminal", term.Event)
	require.Contains(t, term.Data, `"status":"completed"`)
	// The handler closes an already-terminal stream after the terminal frame.
	_, ok := conn.nextEvent(t, 300*time.Millisecond)
	require.False(t, ok)
}

func TestScanStreamLastEventIDReplayAndReset(t *testing.T) {
	f := newStreamFakeStore()
	f.addProject("p1", 1)
	f.addScan(&model.Scan{
		ID: "s1", Seq: 1, ProjectID: "p1", Pipeline: "dns", Status: model.ScanRunning,
		Progress: model.ScanProgress{TotalJobs: 10, Done: 1}, CreatedAt: time.Now(),
	})
	hub := newAPIStreamHub(t, f, nil)
	srv := newStreamServer(t, hub)

	conn1 := openSSE(t, srv.URL+"/api/v1/scans/s1/stream", nil)
	snap1 := expectSnapshotHandshake(t, conn1, "snapshot")
	require.NotEmpty(t, snap1.ID)

	f.mutateScan("s1", func(s *model.Scan) {
		s.Progress = model.ScanProgress{TotalJobs: 10, Done: 5}
	})
	f.mu.Lock()
	f.eventsSeq["s1"] = 7
	f.mu.Unlock()
	hub.NotifyScanChanged("s1")

	var changed sseEvent
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ev := conn1.mustEvent(t, time.Second)
		if ev.Event == "changed" {
			changed = ev
			break
		}
	}
	require.Equal(t, "changed", changed.Event)
	require.NotEmpty(t, changed.ID)
	require.Contains(t, changed.Data, `"summary"`)
	require.Contains(t, changed.Data, `"events"`)
	require.Contains(t, changed.Data, `"latest_event_seq":"7"`)

	// Valid cursor from an earlier snapshot replays the missed notification
	// and then continues live without a reset.
	conn2 := openSSE(t, srv.URL+"/api/v1/scans/s1/stream", map[string]string{"Last-Event-ID": snap1.ID})
	require.Equal(t, "ready", conn2.mustEvent(t, time.Second).Event)
	sawReplay := false
	sawFreshSnapshot := false
	lastID := ""
	for i := 0; i < 5; i++ {
		ev := conn2.mustEvent(t, time.Second)
		require.NotEqual(t, "reset", ev.Event, "valid cursor must not reset")
		if ev.Event == "changed" && ev.ID == changed.ID {
			sawReplay = true
		}
		if sawReplay && ev.Event == "snapshot" && ev.ID != snap1.ID && ev.ID != "" {
			sawFreshSnapshot = true
			lastID = ev.ID
			break
		}
		lastID = ev.ID
	}
	_ = lastID
	require.True(t, sawReplay, "valid cursor must replay missed changed frame")
	require.True(t, sawFreshSnapshot, "valid cursor reconnect sends a fresh snapshot")

	// Wrong instance and bogus cursors reset before the fresh snapshot.
	for _, tc := range []struct {
		name   string
		header map[string]string
		reason string
	}{
		{name: "wrong instance", header: map[string]string{"Last-Event-ID": "v1.otherinst.1"}, reason: "instance_changed"},
		{name: "malformed", header: map[string]string{"Last-Event-ID": "garbage"}, reason: "invalid_cursor"},
		{name: "query cursor expired", header: nil, reason: "no_cursor"},
	} {
		url := srv.URL + "/api/v1/scans/s1/stream"
		if tc.name == "query cursor expired" {
			url += "?last_event_id="
		}
		conn := openSSE(t, url, tc.header)
		require.Equal(t, "ready", conn.mustEvent(t, time.Second).Event)
		reset := conn.mustEvent(t, time.Second)
		require.Equal(t, "reset", reset.Event)
		require.Contains(t, reset.Data, tc.reason)
		require.Empty(t, reset.ID)
		snap := conn.mustEvent(t, time.Second)
		require.Equal(t, "snapshot", snap.Event)
		conn.close()
	}

	conn1.close()
	conn2.close()
	require.True(t, waitActive(t, hub, 0))
}

func TestEventsStreamInvalidProjectAndScopeChanges(t *testing.T) {
	f := newStreamFakeStore()
	f.addProject("p1", 1)
	f.addScan(&model.Scan{
		ID: "s1", Seq: 1, ProjectID: "p1", Pipeline: "dns", Status: model.ScanRunning,
		Policy: json.RawMessage(`{"token":"POLICY-SENTINEL"}`), CreatedAt: time.Now(),
	})
	hub := newAPIStreamHub(t, f, nil)
	srv := newStreamServer(t, hub)

	for _, tc := range []struct {
		url  string
		code int
	}{
		{srv.URL + "/api/v1/events/stream?project_id=does-not-exist", http.StatusNotFound},
		{srv.URL + "/api/v1/events/stream?project_id=", http.StatusBadRequest},
		{srv.URL + "/api/v1/events/stream?project_id=bad%20id", http.StatusBadRequest},
		{srv.URL + "/api/v1/events/stream?project_id=999", http.StatusNotFound},
	} {
		req, err := http.NewRequest(http.MethodGet, tc.url, nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, tc.code, resp.StatusCode, tc.url)
	}

	// Project scope accepts public seq and sends ready + scope snapshot.
	conn := openSSE(t, srv.URL+"/api/v1/events/stream?project_id=1", nil)
	require.Equal(t, http.StatusOK, conn.resp.StatusCode)
	ready := conn.mustEvent(t, time.Second)
	require.Equal(t, "ready", ready.Event)
	require.Contains(t, ready.Data, `"scope":"project"`)
	require.Contains(t, ready.Data, `"project_id":"p1"`)
	reset := conn.mustEvent(t, time.Second)
	require.Equal(t, "reset", reset.Event)
	require.Contains(t, reset.Data, "no_cursor")
	snap := conn.mustEvent(t, time.Second)
	require.Equal(t, "scope_changed", snap.Event)
	require.Contains(t, snap.Data, `"snapshot"`)
	require.NotContains(t, snap.Data, "POLICY-SENTINEL")

	f.addScan(&model.Scan{
		ID: "s2", Seq: 2, ProjectID: "p1", Pipeline: "web", Status: model.ScanPending,
		Policy: json.RawMessage(`{"token":"SCOPE-LEAK-SENTINEL"}`), CreatedAt: time.Now().Add(time.Second),
	})
	hub.NotifyScopeChanged("p1")
	changed := conn.mustEvent(t, 2*time.Second)
	require.Equal(t, "scope_changed", changed.Event)
	require.Contains(t, changed.Data, `"s2"`)
	require.Contains(t, changed.Data, `"created"`)
	require.NotContains(t, changed.Data, "SCOPE-LEAK-SENTINEL")
	require.NotContains(t, changed.Data, "policy")
	conn.close()

	// Omitted project_id is global.
	global := openSSE(t, srv.URL+"/api/v1/events/stream", nil)
	require.Equal(t, "ready", global.mustEvent(t, time.Second).Event)
	require.Equal(t, "reset", global.mustEvent(t, time.Second).Event)
	gsnap := global.mustEvent(t, time.Second)
	require.Contains(t, gsnap.Data, `"scope":"global"`)
	require.NotContains(t, gsnap.Data, "project_id")
	global.close()
	require.True(t, waitActive(t, hub, 0))
}

func TestStreamCapacityReturns429AndReleases(t *testing.T) {
	f := newStreamFakeStore()
	f.addProject("p1", 1)
	f.addScan(&model.Scan{ID: "s1", Seq: 1, ProjectID: "p1", Pipeline: "dns", Status: model.ScanRunning, CreatedAt: time.Now()})
	hub := newAPIStreamHub(t, f, func(c *realtime.Config) {
		c.MaxPerPrincipal = 1
		c.MaxGlobal = 1
	})
	srv := newStreamServer(t, hub)

	conn := openSSE(t, srv.URL+"/api/v1/scans/s1/stream", nil)
	expectSnapshotHandshake(t, conn, "snapshot")

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/scans/s1/stream", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body := new(strings.Builder)
	_, _ = bufio.NewReader(resp.Body).WriteTo(body)
	resp.Body.Close()
	require.Equal(t, http.StatusTooManyRequests, resp.StatusCode)
	require.Equal(t, "5", resp.Header.Get("Retry-After"))

	conn.close()
	require.True(t, waitActive(t, hub, 0))
	conn2 := openSSE(t, srv.URL+"/api/v1/scans/s1/stream", nil)
	expectSnapshotHandshake(t, conn2, "snapshot")
	conn2.close()
}

func TestStreamNilHubReturns501(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := &Router{svc: &service.Services{}}
	engine := gin.New()
	engine.GET("/api/v1/scans/:id/stream", router.scanStream)
	engine.GET("/api/v1/events/stream", router.eventsStream)
	for _, path := range []string{"/api/v1/scans/1/stream", "/api/v1/events/stream"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		engine.ServeHTTP(rec, req)
		require.Equal(t, http.StatusNotImplemented, rec.Code, path)
	}
}

func TestStreamProjectorRedactionAndRoleMasking(t *testing.T) {
	rawSecret := "AKID1234567890abcdefghijXZ"
	sc := &model.Scan{
		ID: "s1", Seq: 1, ProjectID: "p1", Pipeline: "dns", Status: model.ScanRunning,
		Progress: model.ScanProgress{TotalJobs: 4, Done: 1},
		Policy:   json.RawMessage(`{"secret":"POLICY-SENTINEL"}`),
		Targets:  []string{"secret-target.example"},
	}
	for _, viewer := range []bool{true, false} {
		data, err := projectScanSnapshot(sc, time.Now(), viewer)
		require.NoError(t, err)
		text := string(data)
		require.Contains(t, text, `"scan_id":"s1"`)
		require.Contains(t, text, `"done":1`)
		require.NotContains(t, text, "POLICY-SENTINEL")
		require.NotContains(t, text, "policy_snapshot")
		require.NotContains(t, text, "secret-target.example")
	}

	ev := &model.ScanEvent{
		Seq: 5, ScanID: "s1", Type: "asset_discovered", CreatedAt: time.Now(),
		Payload: map[string]any{
			"asset_type":      "secret",
			"value":           rawSecret,
			"context":         "key=" + rawSecret + ";",
			"auth":            map[string]any{"headers": map[string]any{"Authorization": "Bearer AUTH-SENTINEL"}},
			"policy_snapshot": map[string]any{"secret": "POLICY-SENTINEL"},
			"stack":           "goroutine 1 [running]: internal secret stack",
		},
	}
	viewerEv := projectScanEvent(ev, true)
	require.Equal(t, asset.MaskSecretValue(rawSecret), viewerEv.Payload["value"])
	require.NotContains(t, viewerEv.Payload, "context")
	require.NotContains(t, viewerEv.Payload, "policy_snapshot")
	require.NotContains(t, viewerEv.Payload, "stack")
	viewerJSON, err := json.Marshal(viewerEv)
	require.NoError(t, err)
	require.NotContains(t, string(viewerJSON), rawSecret)
	require.NotContains(t, string(viewerJSON), "AUTH-SENTINEL")
	require.NotContains(t, string(viewerJSON), "POLICY-SENTINEL")

	adminEv := projectScanEvent(ev, false)
	adminJSON, err := json.Marshal(adminEv)
	require.NoError(t, err)
	require.NotContains(t, string(adminJSON), "AUTH-SENTINEL")
	require.NotContains(t, string(adminJSON), "POLICY-SENTINEL")
	require.NotContains(t, string(adminJSON), "internal secret stack")
	// Deep copy: the stored event is never mutated.
	require.Equal(t, rawSecret, ev.Payload["value"])
	require.Contains(t, ev.Payload, "policy_snapshot")
}

func TestCapabilitiesConsoleFieldAndEnvSwitches(t *testing.T) {
	gin.SetMode(gin.TestMode)
	readCaps := func(t *testing.T) map[string]any {
		t.Helper()
		router := &Router{svc: &service.Services{ProxyConfigured: func() bool { return false }}}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
		router.listCapabilities(c)
		require.Equal(t, http.StatusOK, rec.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Contains(t, body, "capabilities")
		console, ok := body["console"].(map[string]any)
		require.True(t, ok, "console capability field must be present")
		return console
	}

	t.Setenv("XLENS_CONSOLE_REALTIME", "")
	t.Setenv("XLENS_CONSOLE_SCAN_STREAM", "")
	t.Setenv("XLENS_CONSOLE_SCOPE_STREAM", "")
	console := readCaps(t)
	require.Equal(t, float64(1), console["stream_version"])
	require.Equal(t, true, console["event_window"])
	require.Equal(t, true, console["compact_scans"])
	require.Equal(t, true, console["aggregate_counts"])
	require.Equal(t, true, console["scan_stream"])
	require.Equal(t, true, console["scope_stream"])

	t.Setenv("XLENS_CONSOLE_REALTIME", "0")
	console = readCaps(t)
	require.Equal(t, false, console["scan_stream"])
	require.Equal(t, false, console["scope_stream"])

	t.Setenv("XLENS_CONSOLE_REALTIME", "1")
	t.Setenv("XLENS_CONSOLE_SCAN_STREAM", "false")
	t.Setenv("XLENS_CONSOLE_SCOPE_STREAM", "1")
	console = readCaps(t)
	require.Equal(t, false, console["scan_stream"])
	require.Equal(t, true, console["scope_stream"])
}
