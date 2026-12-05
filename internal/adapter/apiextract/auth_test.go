package apiextract

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// TestExtractAuthenticated guards 批次 A1 end to end at the adapter level: a
// session-protected OpenAPI document is only readable when the Cookie rides
// the spec fetch — before the fix these fetches ran unauthenticated and
// silently 401'd behind login walls.
func TestExtractAuthenticated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "session=abc" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/openapi.json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"openapi":"3.0.0","paths":{"/api/v1/users":{"get":{"operationId":"listUsers"}}}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	origin := srv.URL

	// Without auth: no openapi candidates — the 401 walls the document (the
	// crawl record itself still yields a katana-source candidate; that is
	// local mining, not a fetch).
	var got []capability.ExtractCandidate
	collect := func(c capability.ExtractCandidate) error { got = append(got, c); return nil }
	none := func(capability.SecretResult) error { return nil }
	noneD := func(capability.DomainResult) error { return nil }
	ad := New(Config{}, nil)
	require.NoError(t, ad.Extract(context.Background(), capability.ExtractQuery{
		Origins: []string{origin},
		Records: []capability.ExtractRecord{{URL: origin + "/openapi.json", Method: "GET"}},
		OpenAPI: true,
	}, collect, none, noneD, nil))
	for _, c := range got {
		require.NotEqual(t, "openapi", c.Source, "unauthenticated fetch must not reach the document")
	}

	// With the session cookie the document parses into candidates.
	got = nil
	require.NoError(t, ad.Extract(context.Background(), capability.ExtractQuery{
		Origins: []string{origin},
		Records: []capability.ExtractRecord{{URL: origin + "/openapi.json", Method: "GET"}},
		OpenAPI: true,
		Headers: map[string]string{"Cookie": "session=abc"},
	}, collect, none, noneD, nil))
	require.NotEmpty(t, got)
	found := false
	for _, c := range got {
		if c.Source == "openapi" && c.URL == origin+"/api/v1/users" {
			found = true
		}
	}
	require.True(t, found, "authenticated OpenAPI document must yield the /api/v1/users endpoint: %+v", got)
}
