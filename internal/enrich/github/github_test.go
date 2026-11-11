package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchParsesItems(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/code" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Fatalf("authorization = %q", got)
		}
		w.Header().Set("X-RateLimit-Remaining", "9")
		w.Header().Set("X-RateLimit-Reset", "1700000000")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"total_count": 1,
			"items": []map[string]any{{
				"name": "config.js", "path": "src/config.js", "html_url": "https://github.com/o/r/blob/main/src/config.js",
				"sha": "abc", "score": 1.5,
				"repository": map[string]any{"full_name": "o/r", "html_url": "https://github.com/o/r", "private": false},
			}},
		})
	}))
	defer srv.Close()

	c := New(Config{Token: "tok", BaseURL: srv.URL})
	res, err := c.Search(context.Background(), "example.com", 10)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].Repo != "o/r" || res.Remaining != 9 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestSearchRequiresToken(t *testing.T) {
	if _, err := New(Config{}).Search(context.Background(), "example.com", 1); err != ErrNotConfigured {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
}
