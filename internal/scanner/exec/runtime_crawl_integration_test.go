package exec_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/runtimecrawl"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func runtimeChromePath(t *testing.T) string {
	t.Helper()
	if configured := os.Getenv("XL_RUNTIME_CRAWL_CHROME_PATH"); configured != "" {
		return configured
	}
	if path, ok := launcher.LookPath(); ok {
		return path
	}
	home, err := os.UserHomeDir()
	if err == nil {
		matches, _ := filepath.Glob(filepath.Join(home, ".cache", "ms-playwright", "chromium-*", "chrome-linux64", "chrome"))
		sort.Strings(matches)
		if len(matches) > 0 {
			return matches[len(matches)-1]
		}
	}
	t.Skip("no local Chrome for runtime executor integration")
	return ""
}

func TestRuntimeCrawlExecutorWritesRuntimeAssetsAndObservations(t *testing.T) {
	chrome := runtimeChromePath(t)
	var lazyHits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/api/lazy" {
			lazyHits++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"users":[]}`))
			return
		}
		_, _ = fmt.Fprintf(w, `<html><body><button id="users" role="tab">Users</button><script>
document.getElementById('users').addEventListener('click', () => { fetch('/api/lazy') });
</script></body></html>`)
	}))
	defer server.Close()

	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	crawler := runtimecrawl.New(runtimecrawl.Config{ChromePath: chrome}, nil)
	executor := exec.RuntimeCrawl(crawler, capability.CrawlQuery{MaxPages: 1, MaxResults: 20})
	input, err := json.Marshal([]model.CrawlRoot{{URL: server.URL}})
	require.NoError(t, err)
	job := &model.Job{Inputs: input}
	require.NoError(t, executor.Execute(context.Background(), job, mergerEmit(t, store, "runtime_crawl")))
	require.Positive(t, lazyHits, "the deterministic tab interaction must trigger the lazy request")

	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Search: "/api/lazy", Limit: 10})
	require.NoError(t, err)
	require.NotEmpty(t, assets)
	require.Equal(t, "runtime", assets[0].Source)
	observations, err := store.ListObservations(context.Background(), model.ObservationQuery{ScanID: "s1", Capability: "runtime_crawl"})
	require.NoError(t, err)
	require.NotEmpty(t, observations)
}
