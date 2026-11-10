package katana

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

func TestCrawlURLAllowed(t *testing.T) {
	require.True(t, crawlURLAllowed("https://1w.run", "https://1w.run/blog/"))
	require.True(t, crawlURLAllowed("https://1w.run", "https://www.1w.run:8443/blog/"))
	require.False(t, crawlURLAllowed("https://1w.run", "https://www.cloudflare.com/sign-up"))
	require.False(t, crawlURLAllowed("https://1w.run", "https://1w.run.evil.example/"))
	require.True(t, crawlURLAllowed("http://127.0.0.1:8080", "http://127.0.0.1:8080/docs"))
	require.False(t, crawlURLAllowed("http://127.0.0.1:8080", "http://127.0.0.2:8080/docs"))
	require.False(t, crawlURLAllowed("https://1w.run", "https://1w.run/panel/*"))
	require.False(t, crawlURLAllowed("https://1w.run", "https://1w.run/search?q={term}"))
}

func TestKnownFilesMode(t *testing.T) {
	require.Equal(t, "", knownFilesMode("off", "all"))
	require.Equal(t, "robotstxt", knownFilesMode("robots", "all"))
	require.Equal(t, "sitemapxml", knownFilesMode("", "sitemap"))
	require.Equal(t, "all", knownFilesMode("", ""))
}

func TestCrawlFollowsAnchorsWithLargeInlineScript(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><script>` + strings.Repeat("var payload=1;", 20000) + `</script><a href="/docs">docs</a></body></html>`))
	})
	mux.HandleFunc("/docs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body>docs</body></html>`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	adapter := New(Config{DefaultDepth: 3, Concurrency: 2, RateLimit: 30, Timeout: 10 * time.Second, KnownFiles: "off"}, nil)
	root := srv.URL
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	seen := map[string]bool{}
	err := adapter.Crawl(ctx, capability.CrawlQuery{Root: root, Depth: 3, KnownFiles: "off", ScrapeJSResponses: true}, func(result capability.CrawlResult) error {
		seen[result.URL] = true
		return nil
	})
	require.NoError(t, err)
	t.Logf("crawled URLs: %v", seen)
	require.True(t, seen[root+"/docs"], "large inline scripts must not block anchor discovery")
}

func TestCrawlStopsAtResponseLimit(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			var body strings.Builder
			for i := 0; i < 250; i++ {
				_, _ = fmt.Fprintf(&body, `<a href="/p/%d">p</a>`, i)
			}
			_, _ = w.Write([]byte(`<html><body>` + body.String() + `</body></html>`))
			return
		}
		_, _ = w.Write([]byte(`<html><body>page ` + r.URL.Path + `</body></html>`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	adapter := New(Config{DefaultDepth: 3, Concurrency: 10, RateLimit: 100, Timeout: 20 * time.Second, KnownFiles: "off"}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	count := 0
	err := adapter.Crawl(ctx, capability.CrawlQuery{Root: srv.URL, Depth: 3, KnownFiles: "off"}, func(capability.CrawlResult) error {
		count++
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, maxCrawlResults, count)
}

func TestCrawlCarriesForms(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body>
<form action="/session" method="post"><input name="username"><input name="password" type="password"></form>
</body></html>`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	adapter := New(Config{DefaultDepth: 3, Concurrency: 2, RateLimit: 30, Timeout: 10 * time.Second, KnownFiles: "off"}, nil)
	root := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var results []capability.CrawlResult
	err := adapter.Crawl(ctx, capability.CrawlQuery{
		Root: root, Depth: 3, KnownFiles: "off", FormExtraction: true, ScrapeJSResponses: true,
	}, func(result capability.CrawlResult) error {
		results = append(results, result)
		return nil
	})
	require.NoError(t, err)

	var form *capability.CrawlForm
	for _, result := range results {
		for i := range result.Forms {
			form = &result.Forms[i]
		}
	}
	require.NotNil(t, form, "katana Response.Forms must survive the adapter")
	require.Equal(t, "POST", form.Method)
	require.Equal(t, root+"/session", form.Action)
	require.Equal(t, []string{"username", "password"}, form.Parameters)
}
