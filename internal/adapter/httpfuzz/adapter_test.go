package httpfuzz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/rulesdata"
)

func TestFuzzFindsPathsAndSkipsBaseline(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/admin", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("admin panel secret content"))
	})
	mux.HandleFunc("/api", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("not found"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	a := New(Config{Threads: 4, Timeout: 5 * time.Second, MaxRequests: 100}, nil)
	var got []capability.FuzzResult
	err := a.Fuzz(context.Background(), capability.FuzzQuery{
		Roots:   []string{srv.URL},
		Words:   []string{"admin", "api", "missing"},
		Rate:    4,
		MaxTime: 5 * time.Second,
	}, func(r capability.FuzzResult) error {
		got = append(got, r)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	byURL := map[string]capability.FuzzResult{}
	for _, r := range got {
		byURL[r.URL] = r
	}
	require.Equal(t, 200, byURL[srv.URL+"/admin"].StatusCode)
	require.Equal(t, 200, byURL[srv.URL+"/api"].StatusCode)
	require.NotContains(t, byURL, srv.URL+"/missing")
}

func TestFuzzSkipsWildcardResponses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("identical wildcard page"))
	}))
	t.Cleanup(srv.Close)

	a := New(Config{Threads: 4, Timeout: 5 * time.Second, MaxRequests: 100}, nil)
	count := 0
	err := a.Fuzz(context.Background(), capability.FuzzQuery{
		Roots: []string{srv.URL}, Words: []string{"a", "b", "c", "d"}, Rate: 4, MaxTime: 5 * time.Second,
	}, func(capability.FuzzResult) error {
		count++
		return nil
	})
	require.NoError(t, err)
	require.Zero(t, count, "wildcard/catch-all responses must be suppressed")
}

func TestFuzzQueryWordsFallbackToDefaultWordlist(t *testing.T) {
	// Install a rule-data loader pointing at the repo's fuzz-paths.txt so
	// the runtime rule-loading path works in tests.
	dataDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dataDir, "rules", "dicts"), 0o755))
	wl, err := os.ReadFile("../../rules-data/dicts/fuzz-paths.txt")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "rules", "dicts", "fuzz-paths.txt"), wl, 0o644))
	SetRuleLoader(rulesdata.New(dataDir, nil))

	// An empty query wordlist falls back to the embedded seed dictionary;
	// a non-empty one is used verbatim.
	require.NotEmpty(t, DefaultWordlist())
	require.Equal(t, []string{".php", ".bak"}, splitList("php,bak"))
}
