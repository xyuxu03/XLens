package katana

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

func TestKnownFilesMode(t *testing.T) {
	require.Equal(t, "", knownFilesMode("off", "all"))
	require.Equal(t, "robotstxt", knownFilesMode("robots", "all"))
	require.Equal(t, "sitemapxml", knownFilesMode("", "sitemap"))
	require.Equal(t, "all", knownFilesMode("", ""))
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
