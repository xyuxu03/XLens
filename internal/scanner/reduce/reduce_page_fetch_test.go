package reduce_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/reduce"
)

// TestPageFetchReducer pins the asset-observation contract: a fetched watch
// URL reduces to ONE plain URL finding through the shared merger path, with
// the page_watch provenance and never the raw body.
func TestPageFetchReducer(t *testing.T) {
	red, ok := reduce.For("page_fetch")
	require.True(t, ok, "the page_fetch capability must have a reducer")

	findings := red(capability.PageWatchResult{
		URL:         "https://example.com/watched",
		WatchedURL:  "https://example.com/watched",
		WatchID:     "pw_1",
		StatusCode:  200,
		ContentType: "text/html; charset=utf-8",
		BodyHash:    "abc",
		Length:      42,
		Similarity:  0.75,
		ChangeKind:  "body",
		Changed:     true,
		Recorded:    true,
	})
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, asset.TypeURL, f.Type)
	require.Equal(t, "https://example.com/watched", f.Value)
	require.Equal(t, "page_watch", f.Source)
	require.Equal(t, "page_watch", f.Attrs["source"])
	require.Equal(t, "pw_1", f.Attrs["watch_id"])
	require.Equal(t, 200, f.Attrs["status_code"])
	require.Equal(t, "abc", f.Attrs["body_hash"])
	require.Equal(t, "body", f.Attrs["change_kind"])
	require.Equal(t, true, f.Attrs["changed"])
	require.Equal(t, float64(0.75), f.Attrs["similarity"])
	require.Equal(t, int64(42), f.Attrs["length"])
	require.Nil(t, f.Content, "the raw body never rides the finding")
	require.NotEmpty(t, f.Relations, "the URL joins the web-app membership edge")
}

// TestPageFetchReducerNoWatch: a fetch whose watch vanished mid-scan still
// records the plain URL observation, with the gap explicit.
func TestPageFetchReducerNoWatch(t *testing.T) {
	red, _ := reduce.For("page_fetch")
	findings := red(capability.PageWatchResult{
		URL: "https://example.com/gone", WatchedURL: "https://example.com/gone",
		StatusCode: 200, Length: 10, ChangeKind: "unchanged", Changed: false,
	})
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, "page_watch", f.Source)
	require.Empty(t, f.Attrs["watch_id"])
	require.Equal(t, false, f.Attrs["watch_recorded"])
	require.Equal(t, false, f.Attrs["changed"])
	_, hasSim := f.Attrs["similarity"]
	require.False(t, hasSim, "a zero similarity is omitted, not stored as 0")
}

// TestPageFetchReducerRedirectURL: when the watch URL redirected, the asset
// value is the final URL and the requested URL rides watched_url.
func TestPageFetchReducerRedirectURL(t *testing.T) {
	red, _ := reduce.For("page_fetch")
	findings := red(capability.PageWatchResult{
		URL: "https://example.com/new", WatchedURL: "https://example.com/old",
		WatchID: "pw_2", StatusCode: 200, Length: 3, ChangeKind: "body", Changed: true, Recorded: true,
	})
	require.Len(t, findings, 1)
	require.Equal(t, "https://example.com/new", findings[0].Value)
	require.Equal(t, "https://example.com/old", findings[0].Attrs["watched_url"])
}

// TestPageFetchReducerEmptyDrops: no URL at all reduces to nothing.
func TestPageFetchReducerEmptyDrops(t *testing.T) {
	red, _ := reduce.For("page_fetch")
	require.Empty(t, red(capability.PageWatchResult{}))
}
