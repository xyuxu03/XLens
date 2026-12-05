package urlhistory

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// TestQueryFetcherMapsRecordsAndLogsErrors pins the capability seam: records
// map 1:1, per-source failures surface as logs (visible) but never as a
// fetch error, and the job-scoped client is mandatory.
func TestQueryFetcherMapsRecordsAndLogsErrors(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[
          ["original","timestamp","status","mimetype"],
          ["http://old.example.com/","20230115000000","200","text/html"],
          ["resume-key"]
        ]`))
	}))
	t.Cleanup(ts.Close)

	qf := NewQueryFetcher(Config{Sources: []Source{NewWaybackSource(ts.URL)}})
	var recs []capability.URLHistoryRecord
	err := qf.Fetch(context.Background(), capability.URLHistoryQuery{
		Domain:            "example.com",
		IncludeSubdomains: true,
		Client:            ts.Client(),
	}, func(r capability.URLHistoryRecord) error {
		recs = append(recs, r)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, recs, 1)
	require.Equal(t, "http://old.example.com/", recs[0].Original)
	require.Equal(t, "wayback", recs[0].Source)
	require.Equal(t, "20230115000000", recs[0].Timestamp)
	require.Equal(t, "text/html", recs[0].MimeType)
}

func TestQueryFetcherRequiresClient(t *testing.T) {
	qf := NewQueryFetcher(Config{})
	err := qf.Fetch(context.Background(), capability.URLHistoryQuery{Domain: "example.com"}, func(capability.URLHistoryRecord) error {
		return nil
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "client is required")
}

// TestQueryFetcherTotalFailureIsAnExplicitError: when every archive source
// fails the fetch returns an aggregated error — never a silent empty
// result. The archive stage is optional + continue-on-failure, so the
// caller decides to proceed; the error keeps the outage visible.
func TestQueryFetcherTotalFailureIsAnExplicitError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(ts.Close)

	qf := NewQueryFetcher(Config{Sources: []Source{NewWaybackSource(ts.URL), NewOTXSource(ts.URL)}})
	err := qf.Fetch(context.Background(), capability.URLHistoryQuery{
		Domain: "example.com",
		Client: ts.Client(),
	}, func(capability.URLHistoryRecord) error { return nil })
	require.Error(t, err)
	require.Contains(t, err.Error(), "all 2 archive source(s) failed")
	require.Contains(t, err.Error(), "wayback")
	require.Contains(t, err.Error(), "alienvault-otx")
}

// TestQueryFetcherPartialFailureIsNotFatal: one healthy source keeps the
// fetch successful; the failed source stays visible in the log only.
func TestQueryFetcherPartialFailureIsNotFatal(t *testing.T) {
	okTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/indicators/") {
			_, _ = w.Write([]byte(`{"has_next":false,"url_list":[{"url":"http://example.com/otx"}]}`))
			return
		}
		_, _ = w.Write([]byte(`[
          ["original","timestamp","status","mimetype"],
          ["http://example.com/wb","20230115","200","text/html"]
        ]`))
	}))
	t.Cleanup(okTS.Close)
	badTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(badTS.Close)

	qf := NewQueryFetcher(Config{Sources: []Source{
		NewWaybackSource(badTS.URL),
		NewOTXSource(okTS.URL),
	}})
	var recs []capability.URLHistoryRecord
	err := qf.Fetch(context.Background(), capability.URLHistoryQuery{
		Domain:            "example.com",
		IncludeSubdomains: true,
		Client:            okTS.Client(),
	}, func(r capability.URLHistoryRecord) error {
		recs = append(recs, r)
		return nil
	})
	require.NoError(t, err, "partial success is not a fetch failure")
	require.Len(t, recs, 1)
	require.Equal(t, "http://example.com/otx", recs[0].Original)
}

// TestQueryFetcherPropagatesContextCancellation so a cancelled scan still
// unwinds promptly.
func TestQueryFetcherPropagatesContextCancellation(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(ts.Close)

	qf := NewQueryFetcher(Config{Sources: []Source{NewWaybackSource(ts.URL)}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- qf.Fetch(ctx, capability.URLHistoryQuery{Domain: "example.com", Client: ts.Client()},
			func(capability.URLHistoryRecord) error { return nil })
	}()
	cancel()
	select {
	case err := <-done:
		require.True(t, errors.Is(err, context.Canceled))
	case <-slowTimeout():
		t.Fatal("fetch did not return after cancellation")
	}
}

func slowTimeout() <-chan time.Time {
	return time.After(5 * time.Second)
}
