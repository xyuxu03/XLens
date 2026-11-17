package platform

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/enrich/icp"
	"github.com/xyuxu/xlens/internal/storage"
)

func captchaPNG(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 300, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 300; x++ {
			v := uint8((x*3 + y*5) % 70)
			img.Set(x, y, color.RGBA{R: 30 + v, G: 50 + v, B: 70 + v, A: 255})
		}
	}
	for y := 40; y < 80; y++ {
		for x := 120; x < 160; x++ {
			img.Set(x, y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func fakeMIIT(t *testing.T) *httptest.Server {
	t.Helper()
	big := captchaPNG(t)
	smallBuf := &bytes.Buffer{}
	require.NoError(t, png.Encode(smallBuf, image.NewRGBA(image.Rect(0, 0, 80, 80))))
	small := base64.StdEncoding.EncodeToString(smallBuf.Bytes())
	return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case bytes.HasSuffix([]byte(r.URL.Path), []byte("/auth")):
			_ = json.NewEncoder(rw).Encode(map[string]any{"success": true, "params": map[string]any{"bussiness": "tok", "expire": 300000}})
		case bytes.HasSuffix([]byte(r.URL.Path), []byte("/getCheckImagePoint")):
			_ = json.NewEncoder(rw).Encode(map[string]any{"success": true, "params": map[string]any{"uuid": "u1", "bigImage": big, "smallImage": small}})
		case bytes.HasSuffix([]byte(r.URL.Path), []byte("/checkImage")):
			_ = json.NewEncoder(rw).Encode(map[string]any{"success": true, "params": "sign"})
		case bytes.HasSuffix([]byte(r.URL.Path), []byte("/queryByCondition")):
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"success": true,
				"params": map[string]any{"total": 1, "list": []map[string]any{{
					"domain": "example.com", "unitName": "示例公司", "serviceLicence": "京ICP备1号-1",
				}}},
			})
		default:
			http.NotFound(rw, r)
		}
	}))
}

func TestICPTaskRecoveryCompletesInterruptedTask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	store := storage.NewStore(db)
	srv := fakeMIIT(t)
	defer srv.Close()
	client, err := icp.New(icp.Config{BaseURL: srv.URL, Interval: time.Millisecond, CacheTTL: time.Minute})
	require.NoError(t, err)
	svc := NewICPTaskService(client, store, slog.Default())
	now := time.Now().UTC()
	task := &icp.Task{ID: "icp_interrupted", Query: "example.com", QueryType: "web", Status: icp.TaskRunning, MaxPages: 1, CreatedAt: now, StartedAt: &now}
	require.NoError(t, store.CreateICPTask(ctx, task))
	require.NoError(t, svc.Recover(ctx))
	require.Eventually(t, func() bool {
		got, err := svc.Get(ctx, task.ID)
		return err == nil && got.Status == icp.TaskCompleted
	}, 5*time.Second, 20*time.Millisecond)
	shutdownCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	require.NoError(t, svc.Shutdown(shutdownCtx))
}

func TestICPTaskLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	store := storage.NewStore(db)

	srv := fakeMIIT(t)
	defer srv.Close()
	client, err := icp.New(icp.Config{BaseURL: srv.URL, Interval: time.Millisecond, CacheTTL: time.Minute})
	require.NoError(t, err)
	svc := NewICPTaskService(client, store, slog.Default())

	task, err := svc.Create(ctx, CreateICPTaskRequest{Query: "https://example.com/path", Name: "n"})
	require.NoError(t, err)
	require.Equal(t, "example.com", task.Query)

	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := svc.Get(ctx, task.ID)
		require.NoError(t, err)
		if got.Status.Terminal() {
			require.Equal(t, icp.TaskCompleted, got.Status)
			require.Len(t, got.Records, 1)
			require.Equal(t, "示例公司", got.Records[0].UnitName)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("task did not finish: %+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}

	list, err := svc.List(ctx, icp.TaskQuery{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, 1, list.Total)
	require.Len(t, list.Items, 1)
	require.Equal(t, 1, list.Stats[string(icp.TaskCompleted)])

	// Retry a completed task re-runs it.
	retried, err := svc.Retry(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, icp.TaskPending, retried.Status)
	time.Sleep(100 * time.Millisecond)
	batch, err := svc.Batch(ctx, "delete", []string{task.ID})
	require.NoError(t, err)
	require.Equal(t, 1, batch.Succeeded)
}
