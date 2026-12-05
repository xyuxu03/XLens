package takeover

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

// rerouteTransport rewrites requests to the test server while keeping the
// original Host header (mimics DNS-level CNAME redirection).
type rerouteQueryTransport struct{ target string }

func (r rerouteQueryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := *req.URL
	origHost := req.URL.Host
	u.Scheme = "http"
	u.Host = strings.TrimPrefix(r.target, "http://")
	out := req.Clone(req.Context())
	out.URL = &u
	out.Host = origHost
	return http.DefaultTransport.RoundTrip(out)
}

// TestQueryDetectorMapsConfirmed pins the capability seam: the job-scoped
// client is mandatory and used, the original domain is probed (Host-routed),
// and the result maps into the capability shape.
func TestQueryDetectorMapsConfirmed(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "lost.example.com", r.Host, "capability query must probe the original domain")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(githubFingerprint))
	}))
	t.Cleanup(ts.Close)

	qd := NewQueryDetector(Config{RequestTimeout: 5 * time.Second})
	res, err := qd.Detect(context.Background(), capability.TakeoverQuery{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		Client: &http.Client{Transport: rerouteQueryTransport{target: ts.URL}, Timeout: 5 * time.Second},
	})
	require.NoError(t, err)
	require.Equal(t, "confirmed", res.Status)
	// No hook wired and no precomputed verdict: the wildcard filter never
	// ran — the marker is "none", the finding still reports.
	require.Equal(t, "none", res.WildcardState)
	require.NotNil(t, res.Finding)
	require.Equal(t, "github-pages", res.Finding.Provider)
	require.Equal(t, "github-pages", res.Finding.Rule)
	require.Equal(t, "high", res.Finding.Severity)
	require.Equal(t, "high", res.Finding.Confidence)
	require.NotEmpty(t, res.Finding.Evidence)
}

func TestQueryDetectorRequiresClient(t *testing.T) {
	qd := NewQueryDetector(Config{})
	_, err := qd.Detect(context.Background(), capability.TakeoverQuery{Domain: "a.example.com", CNAME: "team.github.io"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "client is required")
}

// TestQueryDetectorWildcardPassthrough: a precomputed wildcard verdict skips
// probing and maps to the wildcard status without a finding.
func TestQueryDetectorWildcardPassthrough(t *testing.T) {
	qd := NewQueryDetector(Config{})
	res, err := qd.Detect(context.Background(), capability.TakeoverQuery{
		Domain:   "lost.example.com",
		CNAME:    "lost-org.github.io",
		Wildcard: &capability.WildcardVerdict{Wildcard: true, Reason: "zone wildcarded"},
		Client:   &http.Client{}, // never used
	})
	require.NoError(t, err)
	require.Equal(t, "wildcard_zone", res.Status)
	require.Equal(t, "wildcard", res.WildcardState)
	require.Nil(t, res.Finding)
	require.Contains(t, res.Reason, "wildcarded")
}
