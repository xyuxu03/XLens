package service

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/enrich/monitor"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/service/notify"
	"github.com/xyuxu/xlens/internal/storage"
)

func TestNotifyIntelWebhook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	store := storage.NewStore(db)

	var mu sync.Mutex
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		body = string(raw)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc := notify.NewNotificationService(store, store, nil, "http://console", slog.Default())
	svc.SetOutboundRules(netx.Rules{AllowIP: func(ip netip.Addr) bool { return ip.IsLoopback() }})
	enabled := true
	_, err = svc.Create(ctx, notify.NotificationChannelRequest{
		Name: "hook", Kind: "webhook", Config: map[string]any{"url": srv.URL},
		Events: []string{"intel_new"}, Enabled: &enabled,
	})
	require.NoError(t, err)

	svc.NotifyIntel(ctx, &monitor.Monitor{Name: "泄露监控", Kind: monitor.KindGitHub, Query: "example.com"}, []*monitor.Result{
		{Title: "o/r:src/config.js", Severity: "LEAK", URL: "https://github.com/o/r"},
	})
	mu.Lock()
	defer mu.Unlock()
	require.Contains(t, body, "intel_new")
	require.Contains(t, body, "泄露监控")
	require.Contains(t, body, "example.com")
	require.True(t, strings.Contains(body, "o/r"))
}
