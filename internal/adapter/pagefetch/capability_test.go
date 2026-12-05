package pagefetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// TestCapabilityFactoryBindsJobClient pins the factory seam: a nil client
// is rejected (no unguarded dial can ever be created), and the per-job
// client actually performs the request.
func TestCapabilityFactoryBindsJobClient(t *testing.T) {
	_, err := NewCapabilityFactory().NewFetcher(nil, 0, false)
	require.Error(t, err, "nil client must be rejected")

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>hello</html>"))
	}))
	t.Cleanup(ts.Close)

	fetcher, err := NewCapabilityFactory().NewFetcher(ts.Client(), 1<<20, false)
	require.NoError(t, err)
	res, err := fetcher.Fetch(context.Background(), capability.SensitiveFetchRequest{URL: ts.URL})
	require.NoError(t, err)
	require.Equal(t, 200, res.StatusCode)
	require.Contains(t, string(res.Body), "hello")
}

// TestCapabilityFetcherAuthHeaders pins the auth injection path: the
// capability map[string]string headers reach the wire exactly as set
// (Cookie and Authorization included).
func TestCapabilityFetcherAuthHeaders(t *testing.T) {
	var got http.Header
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(ts.Close)

	fetcher, err := NewCapabilityFactory().NewFetcher(ts.Client(), 1<<20, false)
	require.NoError(t, err)
	_, err = fetcher.Fetch(context.Background(), capability.SensitiveFetchRequest{
		URL: ts.URL,
		Headers: map[string]string{
			"Cookie":        "session=abc",
			"Authorization": "Bearer t",
		},
	})
	require.NoError(t, err)
	require.Equal(t, "session=abc", got.Get("Cookie"))
	require.Equal(t, "Bearer t", got.Get("Authorization"))
}

// TestCapabilityFetcherAcceptPDF pins the PDF boundary: application/pdf is
// accepted only when the request asks for it.
func TestCapabilityFetcherAcceptPDF(t *testing.T) {
	pdf := []byte("%PDF-1.4 fake")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(pdf)
	}))
	t.Cleanup(ts.Close)

	fetcher, err := NewCapabilityFactory().NewFetcher(ts.Client(), 1<<20, false)
	require.NoError(t, err)
	_, err = fetcher.Fetch(context.Background(), capability.SensitiveFetchRequest{URL: ts.URL})
	require.Error(t, err, "PDF rejected without AcceptPDF")

	fetcher, err = NewCapabilityFactory().NewFetcher(ts.Client(), 1<<20, true)
	require.NoError(t, err)
	res, err := fetcher.Fetch(context.Background(), capability.SensitiveFetchRequest{
		URL: ts.URL, AcceptPDF: true,
	})
	require.NoError(t, err)
	require.Equal(t, pdf, res.Body, "PDF body stays raw bytes end to end")
	require.Equal(t, "application/pdf", res.ContentType)
}

// TestCapabilityFetcherBinaryRejected keeps media out of the scan path.
func TestCapabilityFetcherBinaryRejected(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 'P', 'N', 'G'})
	}))
	t.Cleanup(ts.Close)

	fetcher, err := NewCapabilityFactory().NewFetcher(ts.Client(), 1<<20, true)
	require.NoError(t, err)
	_, err = fetcher.Fetch(context.Background(), capability.SensitiveFetchRequest{URL: ts.URL})
	require.Error(t, err, "binary content is rejected even with AcceptPDF")
}
