package runtimecrawl

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPathTemplateCollapsesVolatileSegments(t *testing.T) {
	cases := map[string]string{
		"/users/7": "/users/$n",
		"/users/df06d838-97a0-4b4e-9c6f-1a2b3c4d5e6f": "/users/$id",
		"/static/0123456789abcdef0123/app.js":         "/static/$h/app.js",
		"/users/alice":                                "/users/alice",
		"/users/7/posts/12":                           "/users/$n/posts/$n",
		"/api":                                        "/api",
		// Short hex stays literal: 8 hex chars are usually words (dead,
		// beef), not cache busters. Numeric years still collapse.
		"/2016/deadbeef": "/$n/deadbeef",
	}
	for in, want := range cases {
		require.Equal(t, want, pathTemplate(in), "pathTemplate(%q)", in)
	}
}

func TestParamKeySetSortedUnique(t *testing.T) {
	values := url.Values{}
	values.Add("b", "2")
	values.Add("a", "1")
	values.Add("a", "3") // duplicate key, different value
	require.Equal(t, []string{"a", "b"}, paramKeySet(values))

	empty := url.Values{}
	require.Nil(t, paramKeySet(empty))
}

func TestBodyParamKeys(t *testing.T) {
	// Form-urlencoded: names only, values ignored.
	require.Equal(t,
		[]string{"password", "username"},
		bodyParamKeys("application/x-www-form-urlencoded", "username=admin&password=hunter2&username=x"))

	// JSON: top-level keys only; nested structure irrelevant to the key.
	require.Equal(t,
		[]string{"pass", "user"},
		bodyParamKeys("application/json", `{"user":"a","pass":{"deep":"x"}}`))

	// Content types with parameters/charset/vendored suffixes still parse.
	require.Equal(t, []string{"q"},
		bodyParamKeys("application/json; charset=utf-8", `{"q":"x"}`))
	require.Equal(t, []string{"q"},
		bodyParamKeys("application/vnd.api+json", `{"q":"x"}`))

	// Anything else contributes nothing — never guess keys from text/plain
	// or multipart bodies.
	require.Nil(t, bodyParamKeys("text/plain", "username=admin"))
	require.Nil(t, bodyParamKeys("application/json", `not json`))
	require.Nil(t, bodyParamKeys("", ""))
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, ok := normalizeURL(raw)
	require.True(t, ok, raw)
	return u
}

func TestDedupKeyCollapsesValueChurn(t *testing.T) {
	a := mustURL(t, "https://api.example.com/items?page=3&q=x&order=desc")
	b := mustURL(t, "https://api.example.com/items?page=99&q=zzz&order=asc&order=x")
	require.Equal(t,
		dedupKey("GET", a, "xhr", nil),
		dedupKey("GET", b, "xhr", nil),
		"same param name sets must collapse regardless of values or repetition")

	// Different host, method, path shape or tag are distinct surfaces.
	require.NotEqual(t,
		dedupKey("GET", mustURL(t, "https://api.example.com/items"), "xhr", nil),
		dedupKey("GET", mustURL(t, "https://other.example.com/items"), "xhr", nil))
	require.NotEqual(t,
		dedupKey("GET", mustURL(t, "https://api.example.com/items"), "xhr", nil),
		dedupKey("POST", mustURL(t, "https://api.example.com/items"), "xhr", nil))
	require.NotEqual(t,
		dedupKey("GET", mustURL(t, "https://api.example.com/items/7"), "xhr", nil),
		dedupKey("GET", mustURL(t, "https://api.example.com/items/7/history"), "xhr", nil))
	// Complementary observations of the same endpoint stay separate: the
	// DOM link and the fetched document each keep a representative.
	require.NotEqual(t,
		dedupKey("GET", mustURL(t, "https://example.com/x"), "dom", nil),
		dedupKey("GET", mustURL(t, "https://example.com/x"), "document", nil))

	// Body key sets participate; body VALUES do not.
	require.Equal(t,
		dedupKey("POST", mustURL(t, "https://api.example.com/login"), "xhr", []string{"password", "user"}),
		dedupKey("POST", mustURL(t, "https://api.example.com/login"), "xhr", []string{"user", "password"}))
	require.NotEqual(t,
		dedupKey("POST", mustURL(t, "https://api.example.com/login"), "xhr", []string{"user"}),
		dedupKey("POST", mustURL(t, "https://api.example.com/login"), "xhr", []string{"user", "otp"}))
}

func TestSeenStoreFirstObservedWins(t *testing.T) {
	s := newSeenStore()
	key := dedupKey("GET", mustURL(t, "https://example.com/users/1"), "xhr", nil)

	rep, merged := s.claim(key, "https://example.com/users/1")
	require.False(t, merged)
	require.Equal(t, "https://example.com/users/1", rep)

	// Variants merge into the FIRST observed URL: the emitted record is
	// always a real observed URL, never the fabricated /users/$n template.
	rep, merged = s.claim(key, "https://example.com/users/2")
	require.True(t, merged)
	require.Equal(t, "https://example.com/users/1", rep)
	rep, merged = s.claim(key, "https://example.com/users/300")
	require.True(t, merged)
	require.Equal(t, "https://example.com/users/1", rep)

	require.Equal(t, 1, s.uniqueCount())
	require.Equal(t, 2, s.mergedForKey(key))
}
