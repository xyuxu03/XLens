package cve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchParsesNVDResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("keywordSearch") != "nginx" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"totalResults": 1,
			"vulnerabilities": []map[string]any{{
				"cve": map[string]any{
					"id": "CVE-2024-0001", "published": "2024-01-02T03:04:05.000",
					"descriptions": []map[string]any{{"lang": "en", "value": "nginx issue"}},
					"metrics":      map[string]any{"cvssMetricV31": []map[string]any{{"cvssData": map[string]any{"baseScore": 9.8, "baseSeverity": "CRITICAL"}}}},
					"references":   []map[string]any{{"url": "https://example.com/cve"}},
				},
			}},
		})
	}))
	defer srv.Close()

	c := New(Config{BaseURL: srv.URL})
	res, err := c.Search(context.Background(), "nginx", 10)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Items) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	item := res.Items[0]
	if item.ID != "CVE-2024-0001" || item.Severity != "CRITICAL" || item.Score != 9.8 || item.Description != "nginx issue" {
		t.Fatalf("unexpected item: %+v", item)
	}
}
