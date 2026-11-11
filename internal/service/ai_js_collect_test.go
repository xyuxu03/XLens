package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/core/asset"
)

func TestJSCandidateURLsFiltersAndDedups(t *testing.T) {
	assets := []*asset.Asset{
		{Type: asset.TypeURL, Value: "https://a.example.com/static/app.js"},
		{Type: asset.TypeURL, Value: "https://a.example.com/static/app.js"},
		{Type: asset.TypeURL, Value: "https://a.example.com/about"},
		{Type: asset.TypeWebApp, Value: "https://a.example.com/bundle", Attrs: map[string]any{"content_type": "application/javascript; charset=utf-8"}},
		{Type: asset.TypeURL, Value: "https://a.example.com/vendor.js?v=1"},
		{Type: asset.TypeSubdomain, Value: "a.example.com"},
	}
	got := jsCandidateURLs(assets)
	require.Len(t, got, 3)
	require.Equal(t, []string{
		"https://a.example.com/bundle",
		"https://a.example.com/static/app.js",
		"https://a.example.com/vendor.js?v=1",
	}, got)
}

func TestScriptSrcURLsKeepsSameOriginOnly(t *testing.T) {
	html := `<html><head>
	  <script src="/static/app.js"></script>
	  <script src="https://cdn.example.net/lib.js"></script>
	  <script src="js/util.js"></script>
	  <script src="https://a.example.com/abs.js"></script>
	  <script src="data:text/javascript,alert(1)"></script>
	  <script src="/static/app.js"></script>
	</head></html>`
	got := scriptSrcURLs(html, "https://a.example.com/index.html")
	require.Equal(t, []string{
		"https://a.example.com/static/app.js",
		"https://a.example.com/js/util.js",
		"https://a.example.com/abs.js",
	}, got)
}

func TestWebRootsDedupesOrigins(t *testing.T) {
	assets := []*asset.Asset{
		{Type: asset.TypeWebApp, Value: "http://a.example.com:8080/login"},
		{Type: asset.TypeWebApp, Value: "http://a.example.com:8080/dashboard"},
		{Type: asset.TypeWebApp, Value: "https://a.example.com"},
		{Type: asset.TypeURL, Value: "http://a.example.com:8080/x"},
	}
	got := webRoots(assets)
	require.Equal(t, []string{"http://a.example.com:8080", "https://a.example.com"}, got)
}

func TestGroupByOrigin(t *testing.T) {
	got := groupByOrigin([]string{
		"https://a.example.com/a.js", "https://a.example.com/b.js",
		"http://b.example.com/c.js", "not-a-url",
	})
	require.Len(t, got, 2)
	require.Len(t, got["https://a.example.com"], 2)
	require.Len(t, got["http://b.example.com"], 1)
}
