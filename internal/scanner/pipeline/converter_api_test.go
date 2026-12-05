package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// The api_extract stage's output bucket physically mixes record shapes even
// though its contract kind is domain_records. api_records_to_probe_targets
// must pick ONLY the endpoint candidates out of it: JS documents and mined
// domains are never execution targets, and an empty endpoint set must
// convert to zero probe targets (no api_http jobs get materialized).
func TestAPIRecordsToProbeTargetsSelectsEndpointsOnly(t *testing.T) {
	endpoint := func(method, url string) json.RawMessage {
		b, err := json.Marshal(model.EndpointRecord{Method: method, URL: url, Source: "js", Confidence: "candidate"})
		require.NoError(t, err)
		return b
	}
	in := []json.RawMessage{
		endpoint("GET", "https://app.example.test/api/items"),
		// A JS document: url but a content-addressed body hash, no method.
		raw(t, capabilityJSDocument()),
		// A mined domain record: host, no url/method.
		raw(t, model.DomainRecord{Host: "cdn.example.test", From: "https://app.example.test/app.js"}),
		// A secret record (kind/value) — never an endpoint.
		raw(t, model.SecretRecord{Kind: "aws_key", Value: "AKIAIOSFODNN7EXAMPLE"}),
		// Endpoint without a method: not recognizable as an EndpointRecord.
		raw(t, map[string]any{"url": "https://app.example.test/no-method"}),
		endpoint("GET", "https://app.example.test/api/items"), // duplicate
		endpoint("POST", "https://app.example.test/api/submit"),
	}
	got := runConverter[model.ProbeTarget](t, "api_records_to_probe_targets", in)
	require.Equal(t, []model.ProbeTarget{
		{URL: "https://app.example.test/api/items"},
		{URL: "https://app.example.test/api/submit"},
	}, got, "only endpoint records convert; first-seen order is stable")
}

func TestAPIRecordsToProbeTargetsRejectsUnsafeURLs(t *testing.T) {
	in := []json.RawMessage{
		raw(t, model.EndpointRecord{Method: "GET", URL: ""}),
		raw(t, model.EndpointRecord{Method: "GET", URL: "   "}),
		raw(t, model.EndpointRecord{Method: "GET", URL: "not a url"}),
		raw(t, model.EndpointRecord{Method: "GET", URL: "/api/relative/only"}),
		raw(t, model.EndpointRecord{Method: "GET", URL: "ftp://files.example.test/pub"}),
		raw(t, model.EndpointRecord{Method: "GET", URL: "file:///etc/passwd"}),
		raw(t, model.EndpointRecord{Method: "GET", URL: "https://user:secret@app.example.test/api"}),
		raw(t, model.EndpointRecord{Method: "GET", URL: "http://token@app.example.test/api"}),
	}
	got := runConverter[model.ProbeTarget](t, "api_records_to_probe_targets", in)
	require.Empty(t, got, "empty/relative/non-HTTP(S)/userinfo URLs never become execution targets")
}

func TestAPIRecordsToProbeTargetsNoCandidatesNoJobs(t *testing.T) {
	// A bucket of only JS documents + domains converts to nothing: the
	// scheduler materializes zero api_http jobs for such a stage.
	in := []json.RawMessage{
		raw(t, capabilityJSDocument()),
		raw(t, model.DomainRecord{Host: "a.example.test"}),
		raw(t, model.DomainRecord{Host: "b.example.test"}),
	}
	got, err := apiRecordsToProbeTargets(in)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestSafeEndpointURL(t *testing.T) {
	ok := map[string]string{
		"https://app.example.test/api/items?x=1": "https://app.example.test/api/items?x=1",
		"http://192.0.2.10:8080/api":             "http://192.0.2.10:8080/api",
		" HTTPS://app.example.test/api ":         "https://app.example.test/api",
	}
	for in, want := range ok {
		got, valid := safeEndpointURL(in)
		require.True(t, valid, in)
		require.Equal(t, want, got)
	}
	for _, in := range []string{
		"", " ", "javascript:alert(1)", "gopher://h/x", "//no-scheme.example.test/x",
		"https://u:p@host.example.test/x", "mailto:a@b.test", "http://", "https://u@host/x",
	} {
		_, valid := safeEndpointURL(in)
		require.False(t, valid, in)
	}
}

// TestAPIProbeConverterIsRegisteredForTheContractKind pins the registry
// direction: the api stage's contract output is domain_records, so the
// endpoint converter must declare that kind even though it reads the mixed
// bucket — ValidateTemplate relies on the From kind matching the source.
func TestAPIProbeConverterIsRegisteredForTheContractKind(t *testing.T) {
	cv, ok := ConverterByName("api_records_to_probe_targets")
	require.True(t, ok)
	require.Equal(t, InputDomainRecords, cv.From)
	require.Equal(t, InputProbeTargets, cv.To)

	srcInfo, ok := Capability(CapAPIExtract)
	require.True(t, ok)
	require.Equal(t, srcInfo.Contract.Output, cv.From, "the converter reads the api stage's declared output kind")
	dstInfo, ok := Capability(CapHTTPProbe)
	require.True(t, ok)
	require.Equal(t, dstInfo.Contract.Input, cv.To)
}

func raw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func capabilityJSDocument() map[string]any {
	return map[string]any{
		"url":          "https://app.example.test/static/app.js",
		"content_type": "application/javascript",
		"status_code":  200,
		"body_hash":    "deadbeef",
		"size":         128,
	}
}
