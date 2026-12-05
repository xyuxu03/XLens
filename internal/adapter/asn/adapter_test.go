package asn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// lookupStub replaces the Team Cymru TXT lookup with a canned answer.
func lookupStub(txt string, err error) func(context.Context, string) ([]string, error) {
	return func(context.Context, string) ([]string, error) { return []string{txt}, err }
}

// prefixesServer answers every request with body and counts the hits.
func prefixesServer(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func newASAdapter(t *testing.T, cfg Config, lookup func(context.Context, string) ([]string, error), client *http.Client) *Adapter {
	t.Helper()
	cfg.QueriesPerMinute = 600000 // tests must never wait on the limiter
	ad, err := New(cfg, nil)
	require.NoError(t, err)
	ad.lookup = lookup
	if client != nil {
		ad.announcedPrefixes = newPrefixFetcher(Config{
			PrefixSourceURL: cfg.PrefixSourceURL,
			HTTPClient:      client,
		})
	}
	return ad
}

// TestResolveASNComposesPrefixesAndMetadata pins the fix: ResolveASN returns
// the announced prefixes from the public data source COMPOSED with the Team
// Cymru Org/Country metadata. Duplicate and malformed entries are dropped,
// the list is normalized and sorted, and no prefix is ever fabricated.
func TestResolveASNComposesPrefixesAndMetadata(t *testing.T) {
	srv, hits := prefixesServer(t, http.StatusOK, `{
		"status": "ok",
		"data": {"resource": "AS15133", "announced_prefixes": [
			{"prefix": "2001:db8:cd::/48"},
			{"prefix": "203.0.113.0/24"},
			{"prefix": "203.0.113.0/24"},
			{"prefix": "192.0.2.0/24"},
			{"prefix": "not-a-prefix"},
			{"prefix": ""}
		]}
	}`)
	ad := newASAdapter(t, Config{
		PrefixSourceURL: srv.URL,
		HTTPClient:      srv.Client(),
	}, lookupStub("15133 | NL | ripe | 2010-01-01 | Example Org, Inc.", nil), nil)

	rec, err := ad.ResolveASN(context.Background(), 15133)
	require.NoError(t, err)
	require.Equal(t, uint32(15133), rec.ASN)
	require.Equal(t, "Example Org, Inc.", rec.Org)
	require.Equal(t, "NL", rec.Country)
	require.Equal(t, []string{"192.0.2.0/24", "2001:db8:cd::/48", "203.0.113.0/24"}, rec.Prefixes,
		"trimmed, stably de-duplicated, sorted — exactly the announced set")
	require.EqualValues(t, 1, hits.Load(), "one fetch for one uncached resolution")
}

// TestResolveASNServesCachedRecord pins the cache: a second call must not
// re-fetch the source nor re-query the metadata.
func TestResolveASNServesCachedRecord(t *testing.T) {
	srv, hits := prefixesServer(t, http.StatusOK, `{"status":"ok","data":{"announced_prefixes":[{"prefix":"203.0.113.0/24"}]}}`)
	var lookups atomic.Int64
	ad := newASAdapter(t, Config{PrefixSourceURL: srv.URL, HTTPClient: srv.Client()},
		func(context.Context, string) ([]string, error) {
			lookups.Add(1)
			return []string{"15133 | NL | ripe | 2010-01-01 | Example Org, Inc."}, nil
		}, nil)

	first, err := ad.ResolveASN(context.Background(), 15133)
	require.NoError(t, err)
	second, err := ad.ResolveASN(context.Background(), 15133)
	require.NoError(t, err)
	require.Same(t, first, second, "the cached record is served as-is")
	require.EqualValues(t, 1, hits.Load())
	require.EqualValues(t, 1, lookups.Load())
}

// TestResolveASNFailuresAreErrors pins the no-empty-success contract: an
// unavailable, erroring, malformed or empty-prefixes source is a descriptive
// error, and a failed resolution is never cached.
func TestResolveASNFailuresAreErrors(t *testing.T) {
	okBody := `{"status":"ok","data":{"announced_prefixes":[{"prefix":"203.0.113.0/24"}]}}`
	cases := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"http-500", http.StatusInternalServerError, okBody, "HTTP 500"},
		{"http-404", http.StatusNotFound, okBody, "HTTP 404"},
		{"source-error-status", http.StatusOK, `{"status":"error","data":{}}`, `status "error"`},
		{"bad-json", http.StatusOK, `<html>not json</html>`, "decode announced prefixes"},
		{"missing-data", http.StatusOK, `{"status":"ok"}`, "empty or unparsable result"},
		{"no-prefixes", http.StatusOK, `{"status":"ok","data":{"announced_prefixes":[]}}`, "empty or unparsable result"},
		{"all-malformed", http.StatusOK, `{"status":"ok","data":{"announced_prefixes":[{"prefix":"999.1.2.3/4"}]}}`, "empty or unparsable result"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := prefixesServer(t, tc.status, tc.body)
			ad := newASAdapter(t, Config{PrefixSourceURL: srv.URL, HTTPClient: srv.Client()}, lookupStub("", nil), nil)
			rec, err := ad.ResolveASN(context.Background(), 15133)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr)
			require.Nil(t, rec, "no record, and especially no empty-prefixes success")
			assertNotCached(t, ad, 15133, "failures must not be cached")
		})
	}
}

// TestResolveASMMetadataOutageKeepsPrefixes pins the composition semantics:
// a Team Cymru outage degrades Org/Country (warn-logged) but must not void
// the prefixes.
func TestResolveASMMetadataOutageKeepsPrefixes(t *testing.T) {
	srv, _ := prefixesServer(t, http.StatusOK, `{"status":"ok","data":{"announced_prefixes":[{"prefix":"203.0.113.0/24"}]}}`)
	ad := newASAdapter(t, Config{PrefixSourceURL: srv.URL, HTTPClient: srv.Client()},
		lookupStub("", errors.New("dns unavailable")), nil)

	rec, err := ad.ResolveASN(context.Background(), 15133)
	require.NoError(t, err)
	require.Equal(t, []string{"203.0.113.0/24"}, rec.Prefixes)
	require.Empty(t, rec.Org)
	require.Empty(t, rec.Country)
}

// TestResolveASNBadMetadataRecordKeepsPrefixes: an unparsable Cymru TXT is
// metadata noise, not a prefixes failure.
func TestResolveASNBadMetadataRecordKeepsPrefixes(t *testing.T) {
	srv, _ := prefixesServer(t, http.StatusOK, `{"status":"ok","data":{"announced_prefixes":[{"prefix":"203.0.113.0/24"}]}}`)
	ad := newASAdapter(t, Config{PrefixSourceURL: srv.URL, HTTPClient: srv.Client()},
		lookupStub("garbage-without-pipes", nil), nil)

	rec, err := ad.ResolveASN(context.Background(), 15133)
	require.NoError(t, err)
	require.Equal(t, []string{"203.0.113.0/24"}, rec.Prefixes)
}

// TestResolveASNCancellationPropagates: a cancelled context ends the fetch
// promptly with the context error (deterministic: the handler blocks until
// the test releases it).
func TestResolveASNCancellationPropagates(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","data":{}}`))
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	ad := newASAdapter(t, Config{PrefixSourceURL: srv.URL, HTTPClient: srv.Client()}, lookupStub("", nil), nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := ad.ResolveASN(ctx, 15133)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond) // let the request reach the blocking handler
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("ResolveASN did not honor context cancellation")
	}
}

// TestPrefixSourceDefaultIsFixedRIPEstat pins the fixed default source: the
// zero-value config must point at the RIPEstat data API without any cmd-side
// configuration.
func TestPrefixSourceDefaultIsFixedRIPEstat(t *testing.T) {
	require.Contains(t, defaultPrefixSourceURL, "stat.ripe.net/data/announced-prefixes")
}

// TestParseAnnouncedPrefixesValidation covers the pure parser: whitespace is
// trimmed, identical entries de-duplicate, ordering is deterministic, and
// announced prefixes are kept verbatim (no masking, no re-derivation).
func TestParseAnnouncedPrefixesValidation(t *testing.T) {
	got, err := parseAnnouncedPrefixes(15133, []byte(
		`{"status":"ok","data":{"announced_prefixes":[
			{"prefix":"203.0.113.99/24"},
			{"prefix":" 203.0.113.0/24 "},
			{"prefix":"203.0.113.0/24"}]}}`))
	require.NoError(t, err)
	require.Equal(t, []string{"203.0.113.0/24", "203.0.113.99/24"}, got,
		"trimmed, de-duplicated, sorted; each announced prefix kept verbatim")
}

// assertNotCached reads the cache under the adapter lock (test helper).
func assertNotCached(t *testing.T, a *Adapter, asn uint32, msg string) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	_, cached := a.asnCache[asn]
	require.False(t, cached, msg)
}
