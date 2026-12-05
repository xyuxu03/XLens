package extract_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/extract"
)

// fixture serves a realistic app: an OpenAPI spec, a docs page referencing a
// relocated spec, a JS bundle, an HTML form, a GraphQL endpoint and a JSON API.
func fixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
  "openapi": "3.0.0",
  "paths": {
    "/api/users": {
      "get": {"parameters": [{"name": "limit", "in": "query", "schema": {"type": "integer"}}]},
      "post": {"requestBody": {"content": {"application/json": {"schema": {"properties": {"name": {}, "email": {}}}}}}}
    },
    "/api/users/{id}": {
      "delete": {"parameters": [{"name": "id", "in": "path", "schema": {"type": "string"}}]}
    }
  }
}`))
	})
	mux.HandleFunc("/api-docs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><script>SwaggerUIBundle({ url: "/openapi.json" })</script></html>`))
	})
	mux.HandleFunc("/static/app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = w.Write([]byte(`
const BASE = "";
fetch("/api/orders");
axios.post("/api/orders", payload);
axios.get("` + "`/api/v1/items`" + `");
$.ajax({ url: "/api/legacy", type: "POST" });
xhr.open("PUT", "/api/notes");
const JUNK = "https://evil.example.com/steal";  // cross-origin: dropped
`))
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body>
<form action="/auth/login" method="POST">
  <input type="text" name="user">
  <input type="password" name="pass">
</form></body></html>`))
	})
	mux.HandleFunc("/graphql", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"__schema":{
			"queryType":{"name":"Query"},
			"mutationType":{"name":"Mutation"},
			"subscriptionType":null}}}`))
	})
	mux.HandleFunc("/data.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items": [], "total": 3}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestOpenAPIExtractor(t *testing.T) {
	srv := fixtureServer(t)
	cands := extract.Run(context.Background(), srv.Client(), extract.Request{
		Origins: []string{srv.URL},
	}, extract.Gates{OpenAPI: true})
	byKey := map[string]extract.Candidate{}
	for _, c := range cands {
		byKey[c.Method+" "+c.URL] = c
	}
	get := byKey["GET "+srv.URL+"/api/users"]
	require.Equal(t, "openapi", get.Source)
	require.Equal(t, "authoritative", get.Confidence)
	require.Len(t, get.Params, 1)
	require.Equal(t, "limit", get.Params[0].Name)
	require.Equal(t, "query", get.Params[0].In)

	post := byKey["POST "+srv.URL+"/api/users"]
	require.Len(t, post.Params, 2) // requestBody properties
	require.Equal(t, "body", post.Params[0].In)

	del := byKey["DELETE "+srv.URL+"/api/users/{id}"]
	require.Equal(t, "path", del.Params[0].In)
}

func TestOpenAPIExtractorViaDocsPage(t *testing.T) {
	srv := fixtureServer(t)
	// The /api-docs page references /openapi.json — the same spec must be found.
	cands := extract.Run(context.Background(), srv.Client(), extract.Request{
		Origins: []string{srv.URL},
	}, extract.Gates{OpenAPI: true})
	found := false
	for _, c := range cands {
		if c.Source == "openapi" && c.Method == "GET" && strings.HasSuffix(c.URL, "/api/users") {
			found = true
		}
	}
	require.True(t, found, "docs page must lead to the spec")
}

func TestGraphQLIntrospector(t *testing.T) {
	srv := fixtureServer(t)
	cands := extract.Run(context.Background(), srv.Client(), extract.Request{
		Origins: []string{srv.URL},
	}, extract.Gates{GraphQL: true})
	var gql *extract.Candidate
	for i, c := range cands {
		if c.Source == "graphql" {
			gql = &cands[i]
		}
	}
	require.NotNil(t, gql, "graphql candidate")
	require.Equal(t, "POST", gql.Method)
	require.Equal(t, srv.URL+"/graphql", gql.URL)
	require.Equal(t, "authoritative", gql.Confidence)
	names := map[string]bool{}
	for _, p := range gql.Params {
		names[p.Name] = true
	}
	require.True(t, names["Query"])
	require.True(t, names["Mutation"])
}

func TestJSStaticExtractor(t *testing.T) {
	srv := fixtureServer(t)
	cands := extract.Run(context.Background(), srv.Client(), extract.Request{
		Records: []extract.Record{{URL: srv.URL + "/static/app.js"}},
	}, extract.Gates{JS: true})
	byKey := map[string]bool{}
	for _, c := range cands {
		require.Equal(t, "js", c.Source)
		require.Equal(t, "candidate", c.Confidence)
		byKey[c.Method+" "+c.URL] = true
	}
	require.True(t, byKey["GET "+srv.URL+"/api/orders"], "fetch call")
	require.True(t, byKey["POST "+srv.URL+"/api/orders"], "axios.post")
	require.True(t, byKey["GET "+srv.URL+"/api/v1/items"], "template literal")
	require.True(t, byKey["POST "+srv.URL+"/api/legacy"], "$.ajax")
	require.True(t, byKey["PUT "+srv.URL+"/api/notes"], "xhr.open")
	for _, c := range cands {
		require.NotContains(t, c.URL, "evil.example.com", "cross-origin refs dropped")
	}
}

func TestHTMLFormExtractor(t *testing.T) {
	srv := fixtureServer(t)
	var cands []extract.Candidate
	e, ok := extract.ByName("form")
	require.True(t, ok)
	err := e.Extract(context.Background(), srv.Client(), extract.Request{
		Records: []extract.Record{{URL: srv.URL + "/login", StatusCode: 200}},
	}, func(c extract.Candidate) error {
		cands = append(cands, c)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, cands, 1)
	f := cands[0]
	require.Equal(t, "form", f.Source)
	require.Equal(t, "candidate", f.Confidence)
	require.Equal(t, "POST", f.Method)
	require.Equal(t, srv.URL+"/auth/login", f.URL)
	require.Len(t, f.Params, 2)
	for _, p := range f.Params {
		require.Equal(t, "body", p.In)
	}
	require.Equal(t, "application/x-www-form-urlencoded", f.ContentType)
}

func TestHTMLFormExtractorUsesCrawledFormsWithoutRefetch(t *testing.T) {
	e, ok := extract.ByName("form")
	require.True(t, ok)
	var cands []extract.Candidate
	err := e.Extract(context.Background(), nil, extract.Request{
		Records: []extract.Record{{
			URL: "https://x.example.com/login", StatusCode: 200,
			Forms: []extract.Form{{
				Method: "POST", Action: "/session", Enctype: "application/json",
				Parameters: []string{"username", "password"},
			}},
		}},
	}, func(c extract.Candidate) error {
		cands = append(cands, c)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, cands, 1)
	require.Equal(t, "POST", cands[0].Method)
	require.Equal(t, "https://x.example.com/session", cands[0].URL)
	require.Equal(t, "application/json", cands[0].ContentType)
	require.Equal(t, "https://x.example.com/login", cands[0].From)
	require.Len(t, cands[0].Params, 2)
	for _, param := range cands[0].Params {
		require.Equal(t, "body", param.In)
	}
}

func TestResponseExtractor(t *testing.T) {
	srv := fixtureServer(t)
	var cands []extract.Candidate
	e, ok := extract.ByName("response")
	require.True(t, ok)
	err := e.Extract(context.Background(), srv.Client(), extract.Request{
		Records: []extract.Record{{URL: srv.URL + "/data.json", StatusCode: 200}},
	}, func(c extract.Candidate) error {
		cands = append(cands, c)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, cands, 1)
	c := cands[0]
	require.Equal(t, "response", c.Source)
	require.Equal(t, "weak", c.Confidence)
	require.Len(t, c.Params, 2) // items + total fields
}

func TestKatanaExtractor(t *testing.T) {
	cands := extract.Run(context.Background(), nil, extract.Request{
		Records: []extract.Record{
			{URL: "https://x.example.com/api/v1/list?limit=20&sort=name&limit=50", Method: "GET", StatusCode: 200},
			{URL: "https://x.example.com/logo.png"},
		},
	}, extract.Gates{})
	require.Len(t, cands, 1, "static assets skipped")
	require.Equal(t, "katana", cands[0].Source)
	require.Equal(t, "candidate", cands[0].Confidence)
	require.Equal(t, []extract.Param{{Name: "limit", In: "query"}, {Name: "sort", In: "query"}}, cands[0].Params)
}

func TestMergeCanonicalizesEquivalentURLs(t *testing.T) {
	in := []extract.Candidate{
		{Method: "get", URL: "HTTP://Example.COM:80/api/users#frag", Source: "katana", Confidence: "candidate"},
		{Method: "GET", URL: "http://example.com/api/users", Source: "js", Confidence: "candidate",
			Params: []extract.Param{{Name: "page", In: "query"}}},
		{Method: "GET", URL: "http://example.com/api/users?b=2&a=1&a=3", Source: "js", Confidence: "candidate"},
		{Method: "GET", URL: "http://example.com/api/users?a=1&b=2&a=3", Source: "openapi", Confidence: "authoritative"},
		{Method: "GET", URL: "https://example.com:443", Source: "form", Confidence: "candidate"},
		{Method: "GET", URL: "https://example.com/", Source: "form", Confidence: "weak"},
		{Method: "GET", URL: "https://user:pass@example.com/secret", Source: "response", Confidence: "weak"},
		{Method: "GET", URL: "https://example.com/secret", Source: "js", Confidence: "candidate"},
	}

	out := extract.Merge(in)
	require.Len(t, out, 4)

	byURL := map[string]extract.Candidate{}
	for _, c := range out {
		byURL[c.URL] = c
		require.NotContains(t, c.URL, "user:pass")
		require.NotContains(t, c.URL, "#")
	}
	require.Contains(t, byURL, "http://example.com/api/users")
	require.Contains(t, byURL, "http://example.com/api/users?a=1&a=3&b=2",
		"query keys sorted, same-key value order preserved, every value kept")
	require.Contains(t, byURL, "https://example.com/", "empty path and default port normalized")
	require.Contains(t, byURL, "https://example.com/secret", "userinfo dropped")
	require.Equal(t, "candidate", byURL["https://example.com/secret"].Confidence)
	require.Len(t, byURL["http://example.com/api/users"].Params, 1, "params unioned")
}

func TestMergeKeepsDistinctPathsAndQueryValues(t *testing.T) {
	in := []extract.Candidate{
		{Method: "GET", URL: "https://x.example.com/api/users/1", Source: "js", Confidence: "candidate"},
		{Method: "GET", URL: "https://x.example.com/api/users/2", Source: "js", Confidence: "candidate"},
		{Method: "GET", URL: "https://x.example.com/api/users?page=1", Source: "js", Confidence: "candidate"},
		{Method: "GET", URL: "https://x.example.com/api/users?page=2", Source: "js", Confidence: "candidate"},
		{Method: "GET", URL: "https://x.example.com/api/users?page=1&page=2", Source: "js", Confidence: "candidate"},
		{Method: "POST", URL: "https://x.example.com/api/users", Source: "js", Confidence: "candidate"},
	}

	out := extract.Merge(in)
	require.Len(t, out, 6, "different paths, query values and methods stay distinct")
}

func TestMergeDedupAndConfidence(t *testing.T) {
	in := []extract.Candidate{
		{Method: "GET", URL: "https://x.example.com/api/users", Source: "katana", Confidence: "candidate"},
		{Method: "get", URL: "https://x.example.com/api/users", Source: "js", Confidence: "candidate",
			Params: []extract.Param{{Name: "page", In: "query"}}},
		{Method: "GET", URL: "https://x.example.com/api/users", Source: "openapi", Confidence: "authoritative",
			Params: []extract.Param{{Name: "limit", In: "query"}}},
		{Method: "GET", URL: "https://x.example.com/api/users", Source: "response", Confidence: "weak"},
		{Method: "POST", URL: "https://x.example.com/api/users", Source: "openapi", Confidence: "authoritative"},
	}
	out := extract.Merge(in)
	require.Len(t, out, 2)
	get := out[0]
	require.Equal(t, "GET", get.Method)
	require.Equal(t, "authoritative", get.Confidence, "authoritative wins")
	require.Equal(t, "openapi", get.Source)
	require.Len(t, get.Params, 2, "params unioned across sources")
	require.Equal(t, "POST", out[1].Method)
}
