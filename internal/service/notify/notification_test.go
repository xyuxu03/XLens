package notify_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/notify"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestNotificationChannelMaskingAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	ns := notify.NewNotificationService(st, st, servicetest.NewScanSvc(st), "", servicetest.QuietLog())

	ch, err := ns.Create(ctx, notify.NotificationChannelRequest{
		Name:   "hook",
		Kind:   "webhook",
		Config: map[string]any{"url": "https://example.com/hook", "secret": "topsecret"},
		Events: []string{"scan_completed"},
	})
	require.NoError(t, err)
	require.Equal(t, "******", ch.Config["secret"], "secret masked on create response")
	require.Equal(t, "https://example.com", ch.Config["url"], "endpoint path is write-only")

	got, err := ns.Get(ctx, ch.ID)
	require.NoError(t, err)
	require.Equal(t, "******", got.Config["secret"])

	// Sending the mask back keeps the stored secret.
	upd, err := ns.Update(ctx, ch.ID, notify.NotificationChannelRequest{
		Name:   "hook2",
		Kind:   "webhook",
		Config: map[string]any{"url": "https://example.com/hook", "secret": "******"},
		Events: []string{"scan_completed"},
	})
	require.NoError(t, err)
	require.Equal(t, "hook2", upd.Name)
	stored, err := st.GetChannel(ctx, ch.ID)
	require.NoError(t, err)
	require.Equal(t, "topsecret", stored.Config["secret"], "masked secret must not overwrite the stored one")

	// Bad kind / event rejected.
	_, err = ns.Create(ctx, notify.NotificationChannelRequest{Name: "x", Kind: "sms", Config: map[string]any{"url": "u"}, Events: []string{"scan_completed"}})
	require.Error(t, err)
	_, err = ns.Create(ctx, notify.NotificationChannelRequest{Name: "x", Kind: "webhook", Config: map[string]any{"url": "u"}, Events: []string{"bogus"}})
	require.Error(t, err)

	// Per-kind key contract enforced at create/update (422), not at send time.
	_, err = ns.Create(ctx, notify.NotificationChannelRequest{Name: "x", Kind: "webhook", Config: map[string]any{"webhook_url": "u"}, Events: []string{"scan_completed"}})
	require.ErrorContains(t, err, `"url" is required`)
	_, err = ns.Create(ctx, notify.NotificationChannelRequest{Name: "x", Kind: "feishu", Config: map[string]any{"url": "u"}, Events: []string{"scan_completed"}})
	require.ErrorContains(t, err, `"webhook_url" is required`)
	_, err = ns.Create(ctx, notify.NotificationChannelRequest{Name: "x", Kind: "serverchan", Config: map[string]any{"key": "k", "extra": 1}, Events: []string{"scan_completed"}})
	require.ErrorContains(t, err, `unknown config key "extra"`)
	_, err = ns.Update(ctx, ch.ID, notify.NotificationChannelRequest{Name: "x", Kind: "webhook", Config: map[string]any{"secret": "s"}, Events: []string{"scan_completed"}})
	require.ErrorContains(t, err, `"url" is required`)
}

func TestNotificationURLCredentialsAreWriteOnlyAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	ns := notify.NewNotificationService(st, st, nil, "", servicetest.QuietLog())
	rawURL := "https://user:pass@example.com/robot/NOTIFY-PATH-SENTINEL?access_token=NOTIFY-QUERY-SENTINEL"
	ch, err := ns.Create(ctx, notify.NotificationChannelRequest{
		Name: "hook", Kind: "webhook", Events: []string{"scan_completed"},
		Config: map[string]any{"url": rawURL, "secret": "NOTIFY-SECRET-SENTINEL"},
	})
	require.NoError(t, err)
	body, err := json.Marshal(ch)
	require.NoError(t, err)
	for _, sentinel := range []string{"NOTIFY-PATH-SENTINEL", "NOTIFY-QUERY-SENTINEL", "NOTIFY-SECRET-SENTINEL", "user:pass"} {
		require.NotContains(t, string(body), sentinel)
	}

	_, err = ns.Update(ctx, ch.ID, notify.NotificationChannelRequest{
		Name: "renamed", Kind: "webhook", Events: []string{"scan_completed"}, Config: ch.Config,
	})
	require.NoError(t, err)
	stored, err := st.GetChannel(ctx, ch.ID)
	require.NoError(t, err)
	require.Equal(t, rawURL, stored.Config["url"], "origin-only read DTO must not overwrite the full endpoint")
	require.Equal(t, "NOTIFY-SECRET-SENTINEL", stored.Config["secret"])
}

func TestNotificationDispatchNewAssets(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	scans := servicetest.NewScanSvc(st)
	res, err := scans.Create(ctx, scan.CreateScanRequest{
		ProjectID: "proj_p", Strategy: "subdomain", Targets: []string{"example.com"},
	})
	require.NoError(t, err)
	fresh := res.Scan.CreatedAt.Add(time.Minute)
	require.NoError(t, st.UpsertAsset(ctx, &asset.Asset{ID: "a1", ProjectID: "proj_p", Type: asset.TypeSubdomain, Value: "new.example.com", FirstSeen: fresh, LastSeen: fresh}))
	require.NoError(t, st.RecordObservation(ctx, &model.Observation{
		ID: "o1", ScanID: res.Scan.ID, SubjectType: asset.TypeSubdomain, SubjectValue: "new.example.com", State: "new", ObservedAt: fresh,
	}))

	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		bodies = append(bodies, m)
		mu.Unlock()
	}))
	defer srv.Close()

	ns := notify.NewNotificationService(st, st, scans, "", servicetest.QuietLog())
	ns.SetHTTPClient(srv.Client())
	ns.SetOutboundRules(netx.Rules{AllowIP: func(ip netip.Addr) bool { return ip.IsLoopback() }})
	_, err = ns.Create(ctx, notify.NotificationChannelRequest{
		Name: "hook", Kind: "webhook",
		Config: map[string]any{"url": srv.URL},
		Events: []string{"scan_completed", "new_assets"},
	})
	require.NoError(t, err)

	// The production delivery path: a scan_completed event plus one drain.
	_, err = st.AppendEvent(ctx, &model.ScanEvent{ScanID: res.Scan.ID, Type: "scan_completed", CreatedAt: time.Now()})
	require.NoError(t, err)
	ns.DrainOnce(ctx)

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, bodies, 2, "one scan_completed + one new_assets message")
	events := map[string]bool{}
	for _, b := range bodies {
		if e, ok := b["event"].(string); ok {
			events[e] = true
		}
	}
	require.True(t, events["scan_completed"])
	require.True(t, events["new_assets"])
}

func TestNotificationDeliveryRetriesOnlyFailedEvent(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_p", Name: "one"}))
	scans := servicetest.NewScanSvc(st)
	res, err := scans.Create(ctx, scan.CreateScanRequest{ProjectID: "proj_p", Strategy: "subdomain", Targets: []string{"example.com"}})
	require.NoError(t, err)

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	ns := notify.NewNotificationService(st, st, scans, "", servicetest.QuietLog())
	ns.SetHTTPClient(srv.Client())
	ns.SetOutboundRules(netx.Rules{AllowIP: func(ip netip.Addr) bool { return ip.IsLoopback() }})
	_, err = ns.Create(ctx, notify.NotificationChannelRequest{
		Name: "hook", Kind: "webhook", Config: map[string]any{"url": srv.URL}, Events: []string{"scan_completed"},
	})
	require.NoError(t, err)
	seq, err := st.AppendEvent(ctx, &model.ScanEvent{ScanID: res.Scan.ID, Type: "scan_completed", CreatedAt: time.Now()})
	require.NoError(t, err)

	ns.DrainOnce(ctx)
	require.Equal(t, 1, calls, "the temporary failure must be attempted")
	cursor, err := st.GetNotifyCursor(ctx)
	require.NoError(t, err)
	require.Zero(t, cursor, "a failed delivery must not advance the source cursor")

	ns.DrainOnce(ctx)
	require.Equal(t, 2, calls, "the same event must be retried")
	cursor, err = st.GetNotifyCursor(ctx)
	require.NoError(t, err)
	require.Equal(t, seq, cursor)
	delivered, err := st.NotificationDelivered(ctx, seq, mustNotificationChannelID(t, ns), "scan_completed")
	require.NoError(t, err)
	require.True(t, delivered)

	ns.DrainOnce(ctx)
	require.Equal(t, 2, calls, "an acknowledged delivery must never be duplicated")
}

func mustNotificationChannelID(t *testing.T, ns *notify.NotificationService) string {
	t.Helper()
	channels, err := ns.List(context.Background(), "")
	require.NoError(t, err)
	require.Len(t, channels, 1)
	return channels[0].ID
}

// TestNotificationDispatchPageChanged pins the page_changed subscription:
// the event renders watch/url/status/similarity/change_kind metadata, never
// the page body or a secret; delivery is at-least-once (a failed send keeps
// the cursor), exactly-once across retries (the ack dedupes), and an unknown
// event type does not wedge the feed.
func TestNotificationDispatchPageChanged(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_pw", Name: "page watch", CreatedAt: time.Now().UTC()}))
	now := time.Now().UTC().Truncate(time.Microsecond)
	require.NoError(t, st.CreateScanAggregate(ctx,
		&model.TargetSet{ID: "ts_pw", ProjectID: "proj_pw", Name: "page watch", Origin: "inline", CreatedAt: now},
		nil,
		&model.Scan{ID: "scan_pw", ProjectID: "proj_pw", TargetSetID: "ts_pw", Pipeline: "page_watch", Status: model.ScanRunning, CreatedAt: now},
		[]*model.Stage{{ID: "st_pw", ScanID: "scan_pw", Name: "page_fetch", Capability: "page_fetch", Status: model.StagePending, CreatedAt: now}},
	))
	require.NoError(t, st.CreatePageWatch(ctx, &storage.PageWatch{
		ID: "pw_evt", ProjectID: "proj_pw", URL: "https://example.com/watch", Kind: storage.PageWatchKindPage,
		Enabled: true, Interval: time.Minute, CreatedAt: now, UpdatedAt: now,
	}))

	baseline := func() {
		t.Helper()
		// The version gate requires the real previous last_hash/updated_at:
		// read the watch (last_hash='', updated_at=created) before the write,
		// exactly what a production caller derives.
		w, werr := st.GetPageWatch(ctx, "proj_pw", "pw_evt")
		require.NoError(t, werr)
		_, err := st.RecordPageFetch(ctx, storage.PageFetchInput{
			ProjectID: "proj_pw", WatchID: "pw_evt", ScanID: "scan_pw", URL: "https://example.com/watch",
			StatusCode: 200, BodyHash: asset.ContentHash([]byte("PAGE-BODY-SENTINEL-1")), Body: []byte("PAGE-BODY-SENTINEL-1"),
			ContentType: "text/html; charset=utf-8", Length: 20, ChangeKind: storage.ChangeKindBoth,
			FetchedAt: now, Changed: true, RecordObservation: true, NotifyChange: false,
			PrevHash: w.LastHash, PrevUpdatedAt: w.UpdatedAt,
		})
		require.NoError(t, err)
	}
	baseline()
	// The changed fetch derives its decision from the state the baseline
	// transaction wrote (the version gate requires the real previous
	// last_hash/updated_at; updated_at is the transaction stamp, not
	// FetchedAt).
	prev, perr := st.GetPageWatch(ctx, "proj_pw", "pw_evt")
	require.NoError(t, perr)
	_, err := st.RecordPageFetch(ctx, storage.PageFetchInput{
		ProjectID: "proj_pw", WatchID: "pw_evt", ScanID: "scan_pw", URL: "https://example.com/watch",
		StatusCode: 201, BodyHash: asset.ContentHash([]byte("PAGE-BODY-SENTINEL-2")), Body: []byte("PAGE-BODY-SENTINEL-2"),
		ContentType: "text/html; charset=utf-8", Length: 20, Similarity: 0.875,
		ChangeKind: storage.ChangeKindBoth, FetchedAt: now.Add(time.Second),
		Changed: true, RecordObservation: true, NotifyChange: true,
		PrevHash: prev.LastHash, PrevUpdatedAt: prev.UpdatedAt,
	})
	require.NoError(t, err)
	// An event type the worker does not know must be skipped, not wedge the
	// feed: append it after the page_changed event.
	_, err = st.AppendEvent(ctx, &model.ScanEvent{ScanID: "scan_pw", Type: "mystery_event", CreatedAt: now.Add(2 * time.Second)})
	require.NoError(t, err)

	calls := 0
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls++
		n := calls
		if n > 1 {
			bodies = append(bodies, string(b))
		}
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	ns := notify.NewNotificationService(st, st, servicetest.NewScanSvc(st), "https://console.example", servicetest.QuietLog())
	ns.SetHTTPClient(srv.Client())
	ns.SetOutboundRules(netx.Rules{AllowIP: func(ip netip.Addr) bool { return ip.IsLoopback() }})
	_, err = ns.Create(ctx, notify.NotificationChannelRequest{
		Name: "hook", Kind: "webhook", Config: map[string]any{"url": srv.URL},
		Events: []string{"page_changed"},
	})
	require.NoError(t, err)

	// First pass: the send fails, so the source cursor stays put.
	ns.DrainOnce(ctx)
	cursor, err := st.GetNotifyCursor(ctx)
	require.NoError(t, err)
	require.Zero(t, cursor, "a failed page_changed delivery must not advance the cursor")

	// Second pass: the same event is retried and acknowledged; the unknown
	// event after it is skipped and the cursor advances past it.
	ns.DrainOnce(ctx)
	mu.Lock()
	gotCalls := calls
	delivered := append([]string(nil), bodies...)
	mu.Unlock()
	require.Equal(t, 2, gotCalls, "the failed page_changed delivery must be retried")
	require.Len(t, delivered, 1)
	msg := delivered[0]
	require.Contains(t, msg, `"event":"page_changed"`)
	require.Contains(t, msg, "https://example.com/watch")
	require.Contains(t, msg, "pw_evt")
	require.Contains(t, msg, "201")
	require.Contains(t, msg, "0.8750")
	require.Contains(t, msg, "both")
	for _, sentinel := range []string{"PAGE-BODY-SENTINEL", "secret"} {
		require.NotContains(t, msg, sentinel, "event messages must never carry page bodies or secrets")
	}
	cursor, err = st.GetNotifyCursor(ctx)
	require.NoError(t, err)
	require.NotZero(t, cursor, "the feed must advance past the handled and unknown events")

	// Third pass: the ack suppresses duplication.
	ns.DrainOnce(ctx)
	mu.Lock()
	gotCalls = calls
	mu.Unlock()
	require.Equal(t, 2, gotCalls, "an acknowledged event must never be re-sent")
}

// TestPageChangedEventCatalog pins the subscribable event surface.
func TestPageChangedEventCatalog(t *testing.T) {
	require.Contains(t, notify.EventCatalog(), "page_changed")
}
