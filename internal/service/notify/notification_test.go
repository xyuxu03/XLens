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

	ns.NotifyScan(ctx, res.Scan.ID, "scan_completed")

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
