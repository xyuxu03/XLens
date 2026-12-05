package takeover

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const githubFingerprint = "There isn't a GitHub Pages site here."

// newGitHubServer returns a test server that answers like an unclaimed
// GitHub Pages site, plus a request counter.
func newGitHubServer(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(githubFingerprint))
	}))
	t.Cleanup(ts.Close)
	return ts, &hits
}

func newDetector(t *testing.T, cfg Config) *Detector {
	t.Helper()
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 5 * time.Second}
	}
	d, err := New(cfg)
	require.NoError(t, err)
	return d
}

func TestDetectConfirmed(t *testing.T) {
	ts, hits := newGitHubServer(t)
	d := newDetector(t, Config{Client: ts.Client()})

	res, err := d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status)
	require.NotNil(t, res.Finding)
	require.Equal(t, "github-pages", res.Finding.Provider)
	require.Equal(t, "github-pages", res.Finding.Rule)
	require.Equal(t, "lost.example.com", res.Finding.Domain)
	require.Equal(t, "lost-org.github.io", res.Finding.CNAME)
	require.Equal(t, 404, res.Finding.StatusCode)
	require.Equal(t, ts.URL, res.Finding.MatchedURL)
	require.NotEmpty(t, res.Finding.Evidence)
	require.Equal(t, SevHigh, res.Finding.Severity)
	require.Equal(t, ConfHigh, res.Finding.Confidence)
	require.Equal(t, int64(1), hits.Load())
	// result never echoes configured/request headers
	blob, _ := json.Marshal(res)
	require.NotContains(t, string(blob), "Authorization")
}

func TestDetectDerivedURLs(t *testing.T) {
	// No explicit URLs: probes must target the ORIGINAL domain (the
	// provider routes by Host), not the CNAME target.
	var gotHost atomic.Value
	var hits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotHost.Store(r.Host)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(githubFingerprint))
	}))
	t.Cleanup(ts.Close)
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: rerouteTransport{target: ts.URL},
	}
	d := newDetector(t, Config{Client: client})

	res, err := d.Detect(context.Background(), Input{
		Domain: "LOST.Example.com.", // case + trailing dot are normalised
		CNAME:  "lost-org.github.io",
	})
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status)
	require.Equal(t, "lost.example.com", res.Domain)
	require.Equal(t, "lost-org.github.io", res.CNAME)
	require.Equal(t, "lost.example.com", gotHost.Load(),
		"default probes must present the original subdomain as Host, never the CNAME target")
	require.Equal(t, int64(2), hits.Load()) // https + http probes
	schemes := map[string]bool{}
	for _, a := range res.Attempts {
		switch {
		case strings.HasPrefix(a.URL, "https://lost.example.com"):
			schemes["https"] = true
		case strings.HasPrefix(a.URL, "http://lost.example.com"):
			schemes["http"] = true
		default:
			t.Fatalf("probe URL %q must target the original domain, not the CNAME", a.URL)
		}
	}
	require.True(t, schemes["https"], "derived https URL should be probed")
	require.True(t, schemes["http"], "derived http URL should be probed")
}

// rerouteTransport rewrites every request to the test server while keeping
// the ORIGINAL Host header — mimicking a CNAME, where the connection lands
// on other infrastructure but the requested host (and thus the Host
// header) is unchanged.
type rerouteTransport struct{ target string }

func (r rerouteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := *req.URL
	origHost := req.URL.Host
	u.Scheme = "http"
	u.Host = strings.TrimPrefix(r.target, "http://")
	out := req.Clone(req.Context())
	out.URL = &u
	out.Host = origHost
	return http.DefaultTransport.RoundTrip(out)
}

func TestDetectNoCNAMEAndNoRuleMatch(t *testing.T) {
	ts, hits := newGitHubServer(t)
	d := newDetector(t, Config{Client: ts.Client()})

	res, err := d.Detect(context.Background(), Input{Domain: "a.example.com"})
	require.NoError(t, err)
	require.Equal(t, StatusNotVulnerable, res.Status)
	require.Contains(t, res.Reason, "no CNAME")
	require.Empty(t, res.Attempts)

	res, err = d.Detect(context.Background(), Input{
		Domain: "a.example.com",
		CNAME:  "unrelated.invalid-zone.example",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusNotVulnerable, res.Status)
	require.Contains(t, res.Reason, "no rule matches")
	require.Empty(t, res.Attempts)
	require.Zero(t, hits.Load(), "no HTTP probe may run without a candidate rule")
}

func TestDetectEvidenceMismatch(t *testing.T) {
	var hits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>plain 200 landing page</html>"))
	}))
	t.Cleanup(ts.Close)

	d := newDetector(t, Config{Client: ts.Client()})
	res, err := d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusNotVulnerable, res.Status)
	require.Nil(t, res.Finding)
	require.Contains(t, res.Reason, "no HTTP evidence matched")
	require.NotEmpty(t, res.Attempts)
	for _, a := range res.Attempts {
		require.False(t, a.Matched)
		require.Empty(t, a.Evidence)
		require.Equal(t, 200, a.StatusCode)
	}
	require.Equal(t, int64(1), hits.Load())
}

func TestDetectWildcard(t *testing.T) {
	ts, hits := newGitHubServer(t)

	// Precomputed verdict wins.
	d := newDetector(t, Config{Client: ts.Client()})
	res, err := d.Detect(context.Background(), Input{
		Domain:   "lost.example.com",
		CNAME:    "lost-org.github.io",
		URLs:     []string{ts.URL},
		Wildcard: &WildcardResult{Wildcard: true, Reason: "random.example.com resolved"},
	})
	require.NoError(t, err)
	require.Equal(t, StatusWildcard, res.Status)
	require.Equal(t, WildcardZone, res.WildcardState)
	require.Nil(t, res.Finding)
	require.Contains(t, res.Reason, "random.example.com")
	require.Zero(t, hits.Load())

	// Hook-provided verdict, plus hook error must not block the check.
	hookCalled := false
	d = newDetector(t, Config{
		Client: ts.Client(),
		WildcardHook: func(ctx context.Context, domain string) (WildcardResult, error) {
			hookCalled = true
			if domain == "wild.example.com" {
				return WildcardResult{Wildcard: true, Reason: "wildcard zone"}, nil
			}
			return WildcardResult{}, errors.New("dns backend down")
		},
	})
	res, err = d.Detect(context.Background(), Input{
		Domain: "wild.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.True(t, hookCalled)
	require.Equal(t, StatusWildcard, res.Status)

	res, err = d.Detect(context.Background(), Input{
		Domain: "ok.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status, "hook error must not block probing")
	require.Equal(t, WildcardFailed, res.WildcardState, "hook error must leave an explicit unverified marker")
	require.Contains(t, res.Reason, "wildcard", "confirmed results must not silently claim wildcard filtering")
}

func TestDetectWildcardStates(t *testing.T) {
	ts, _ := newGitHubServer(t)
	input := Input{Domain: "lost.example.com", CNAME: "lost-org.github.io", URLs: []string{ts.URL}}

	// No hook at all: the filter never ran.
	d := newDetector(t, Config{Client: ts.Client()})
	res, err := d.Detect(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status)
	require.Equal(t, WildcardNone, res.WildcardState)

	// Hook succeeded with a non-wildcard verdict.
	d = newDetector(t, Config{
		Client: ts.Client(),
		WildcardHook: func(context.Context, string) (WildcardResult, error) {
			return WildcardResult{}, nil
		},
	})
	res, err = d.Detect(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status)
	require.Equal(t, WildcardVerified, res.WildcardState)
	require.Empty(t, res.Reason, "a verified wildcard filter leaves confirmed results unannotated")

	// Precomputed non-wildcard input also counts as verified.
	d = newDetector(t, Config{Client: ts.Client()})
	precomputed := input
	precomputed.Wildcard = &WildcardResult{}
	res, err = d.Detect(context.Background(), precomputed)
	require.NoError(t, err)
	require.Equal(t, WildcardVerified, res.WildcardState)

	// Hook failure on a not_vulnerable result keeps the marker too.
	d = newDetector(t, Config{
		Client: ts.Client(),
		WildcardHook: func(context.Context, string) (WildcardResult, error) {
			return WildcardResult{}, errors.New("resolver down")
		},
	})
	res, err = d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "unrelated.invalid-zone.example",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusNotVulnerable, res.Status)
	require.Equal(t, WildcardFailed, res.WildcardState)
}

func TestDetectTransportErrorIsInconclusive(t *testing.T) {
	d := newDetector(t, Config{Client: &http.Client{Timeout: 2 * time.Second}})
	res, err := d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{"http://127.0.0.1:1/"}, // nothing listens here
	})
	require.NoError(t, err)
	require.Equal(t, StatusInconclusive, res.Status)
	require.NotNil(t, res.Err)
	require.Contains(t, res.Reason, "failed")
	for _, a := range res.Attempts {
		require.NotEmpty(t, a.Err)
		require.False(t, a.Matched)
	}
}

func TestDetectBodyLimit(t *testing.T) {
	// Fingerprint beyond the cap: the unread tail could hold the
	// fingerprint, so the answer must be inconclusive — never a
	// definitive not_vulnerable.
	var hits atomic.Int64
	big := func(pad int, fingerprintFirst bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusNotFound)
			if fingerprintFirst {
				_, _ = w.Write([]byte(githubFingerprint))
			}
			_, _ = w.Write(make([]byte, pad))
			if !fingerprintFirst {
				_, _ = w.Write([]byte(githubFingerprint))
			}
		}
	}
	ts := httptest.NewServer(big(4096, false))
	t.Cleanup(ts.Close)

	d := newDetector(t, Config{Client: ts.Client(), MaxBodyBytes: 64})
	res, err := d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusInconclusive, res.Status, "truncation hides the unread tail; not_vulnerable would be wrong")
	require.NotNil(t, res.Err)
	require.Contains(t, res.Reason, "truncated")
	require.Len(t, res.Attempts, 1)
	require.True(t, res.Attempts[0].TruncatedBody)
	require.False(t, res.Attempts[0].Matched)

	// Fingerprint inside the cap: still confirmed.
	ts2 := httptest.NewServer(big(4096, true))
	t.Cleanup(ts2.Close)
	d2 := newDetector(t, Config{Client: ts2.Client(), MaxBodyBytes: 64})
	res, err = d2.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{ts2.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status)
	require.True(t, res.Attempts[0].TruncatedBody)
}

func TestDetectTruncationSemantics(t *testing.T) {
	// bigBeyond serves the fingerprint after 4 KiB of padding: with
	// MaxBodyBytes=64 the response is truncated without evidence.
	bigBeyond := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(make([]byte, 4096))
			_, _ = w.Write([]byte(githubFingerprint))
		}))
	}
	plain := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>plain 200 landing page</html>"))
		}))
	}
	bigTS, plainTS := bigBeyond(), plain()
	t.Cleanup(func() { bigTS.Close(); plainTS.Close() })

	// (a) truncated success + untruncated success, no evidence: the
	// untruncated response makes not_vulnerable decisive.
	d := newDetector(t, Config{Client: &http.Client{Timeout: 5 * time.Second}, MaxBodyBytes: 64})
	res, err := d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{bigTS.URL, plainTS.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusNotVulnerable, res.Status, "one fully-read response without evidence is decisive")
	require.Nil(t, res.Err)

	// (b) truncated success + failed probe, no evidence: inconclusive.
	res, err = d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{bigTS.URL, "http://127.0.0.1:1/"},
	})
	require.NoError(t, err)
	require.Equal(t, StatusInconclusive, res.Status)
	require.NotNil(t, res.Err)
	require.Contains(t, res.Reason, "truncated")
}

func TestDetectContextCancel(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // hang until the caller gives up
	}))
	t.Cleanup(ts.Close)

	d := newDetector(t, Config{Client: &http.Client{}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := d.Detect(ctx, Input{
			Domain: "lost.example.com",
			CNAME:  "lost-org.github.io",
			URLs:   []string{ts.URL},
		})
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("Detect did not return after context cancellation")
	}
}

func TestDetectHeadersSentButNeverEchoed(t *testing.T) {
	var gotAuth atomic.Value
	var hits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotAuth.Store(r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(githubFingerprint))
	}))
	t.Cleanup(ts.Close)

	d := newDetector(t, Config{
		Client: ts.Client(),
		Headers: map[string]string{
			"Authorization": "Bearer topsecret-token",
			"X-Api-Key":     "abcd-secret",
		},
	})
	res, err := d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status)
	require.Equal(t, "Bearer topsecret-token", gotAuth.Load(), "configured headers must be sent")

	blob, _ := json.Marshal(res)
	require.NotContains(t, string(blob), "topsecret")
	require.NotContains(t, string(blob), "abcd-secret")
	require.NotContains(t, string(blob), "Authorization")
}

func TestDetectRedirectPolicyInjection(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dead" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(githubFingerprint))
			return
		}
		w.Header().Set("Location", "/dead")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(ts.Close)

	// Default client policy: redirects are followed, evidence found.
	d := newDetector(t, Config{Client: ts.Client()})
	res, err := d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status)
	require.True(t, strings.HasSuffix(res.Finding.MatchedURL, "/dead"))

	// Injected no-follow policy: the 302 body carries no evidence.
	d = newDetector(t, Config{
		Client: ts.Client(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	})
	res, err = d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "lost-org.github.io",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusNotVulnerable, res.Status)
	require.Len(t, res.Attempts, 1)
	require.Equal(t, 302, res.Attempts[0].StatusCode)
}

func TestHeaderEvidenceRule(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Fastly-Error", "unknown domain")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("oops"))
	}))
	t.Cleanup(ts.Close)

	rules := []Rule{{
		Name:           "hdr-test",
		Provider:       "hdr-test",
		CNAMESuffixes:  []string{"example.net"},
		HeaderContains: map[string]string{"X-Fastly-Error": "UNKNOWN DOMAIN"},
	}}
	d := newDetector(t, Config{Client: ts.Client(), Rules: rules})
	res, err := d.Detect(context.Background(), Input{
		Domain: "x.example.com",
		CNAME:  "cdn.example.net",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status)
	require.Contains(t, res.Finding.Evidence[0], "X-Fastly-Error")
}

func TestNewRejectsBadConfig(t *testing.T) {
	_, err := New(Config{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "Client")

	_, err = New(Config{Client: &http.Client{}, Rules: []Rule{{Provider: "p", CNAMESuffixes: []string{"x"}}}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "fingerprint")

	_, err = New(Config{Client: &http.Client{}, Rules: []Rule{{
		Provider: "p", CNAMESuffixes: []string{"x"}, BodyAll: []string{"boom"}, StatusCodes: []int{99},
	}}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "status code")
}

func TestDefaultRulesAreValid(t *testing.T) {
	_, err := compileRules(DefaultRules())
	require.NoError(t, err)
}

func TestParseRulesJSON(t *testing.T) {
	raw := `[
		{"name":"custom","provider":"custom-cdn","cnamesuffixes":["cdn.exampleinfra"],
		 "bodyall":["Custom CDN: no such site"],"severity":"medium"},
		{"provider":"","bodyall":["x"]}
	]`
	_, err := ParseRulesJSON([]byte(raw))
	require.Error(t, err) // second rule is invalid (no provider)

	raw = `[
		{"name":"custom","provider":"custom-cdn","cnamesuffixes":["cdn.exampleinfra"],
		 "bodyall":["Custom CDN: no such site"],"severity":"medium"}
	]`
	rules, err := ParseRulesJSON([]byte(raw))
	require.NoError(t, err)
	require.Len(t, rules, 1)
	require.Equal(t, SevMedium, rules[0].Severity)
	require.Equal(t, ConfHigh, rules[0].Confidence, "confidence defaults are filled in")
}

func TestParseRulesJSONAndUseThem(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("Custom CDN: no such site"))
	}))
	t.Cleanup(ts.Close)

	rules, err := ParseRulesJSON([]byte(`[{
		"provider":"custom-cdn",
		"cnameSuffixes":["custcdn.example"],
		"bodyAll":["Custom CDN: no such site"],
		"statusCodes":[404],
		"severity":"medium","confidence":"low"
	}]`))
	require.NoError(t, err)

	d := newDetector(t, Config{Client: ts.Client(), Rules: rules})
	res, err := d.Detect(context.Background(), Input{
		Domain: "lost.example.com",
		CNAME:  "site.custcdn.example",
		URLs:   []string{ts.URL},
	})
	require.NoError(t, err)
	require.Equal(t, StatusConfirmed, res.Status)
	require.Equal(t, SevMedium, res.Finding.Severity)
	require.Equal(t, ConfLow, res.Finding.Confidence)
}

func TestProbeURLsAndNormalizeHost(t *testing.T) {
	require.Equal(t, []string{"https://a.b", "http://a.b"}, probeURLs(nil, "a.b", nil, testLogger(t)))
	require.Equal(t, []string{"https://c.d"}, probeURLs([]string{"https"}, "c.d", nil, testLogger(t)))
	require.Equal(t, []string{"http://127.0.0.1:8080/x"}, probeURLs(nil, "ignored", []string{"http://127.0.0.1:8080/x"}, testLogger(t)))
	require.Equal(t, "team.github.io", normalizeHost("Team.GitHub.IO."))
	require.Equal(t, "team.github.io", normalizeHost("https://Team.GitHub.io/path?x=1"))
	require.Equal(t, "h.example", normalizeHost("h.example:8443"))
}

func testLogger(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.Default()
}
