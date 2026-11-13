package platform

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/enrich/github"
	"github.com/xyuxu/xlens/internal/enrich/monitor"
	"github.com/xyuxu/xlens/internal/storage"
)

func TestIntelMonitorRunDeduplicates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	store := storage.NewStore(db)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"total_count": 1,
			"items": []map[string]any{{
				"name": "config.js", "path": "src/config.js", "html_url": "https://github.com/o/r/blob/main/src/config.js",
				"sha": "abc", "repository": map[string]any{"full_name": "o/r", "html_url": "https://github.com/o/r"},
			}},
		})
	}))
	defer srv.Close()

	gh := github.New(github.Config{Token: "tok", BaseURL: srv.URL})
	svc := NewIntelMonitorService(store, gh, nil, slog.Default())

	m, err := svc.Create(ctx, IntelMonitorRequest{Name: "leak", Kind: monitor.KindGitHub, Query: "example.com", Cron: "0 3 * * *"})
	require.NoError(t, err)
	run, err := svc.RunNow(ctx, m.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", run.Status)
	require.Equal(t, 1, run.NewCount)

	run, err = svc.RunNow(ctx, m.ID)
	require.NoError(t, err)
	require.Equal(t, 0, run.NewCount, "second run must not duplicate results")

	view, err := svc.Results(ctx, m.ID)
	require.NoError(t, err)
	require.Len(t, view.Results, 1)
	require.Len(t, view.Runs, 2)
	require.Equal(t, 2, view.Monitor.RunCount)
	require.NotNil(t, view.Monitor.NextRunAt)
}
