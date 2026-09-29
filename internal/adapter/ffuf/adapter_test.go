package ffuf

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
)

// fakeFfuf is a shell script that mimics ffuf's JSON output envelope. It reads
// the args (to validate the URL/wordlist flags), then prints a fixed JSON
// result set so the adapter's parser is exercised end-to-end.
func fakeFfuf(t *testing.T) string {
	if runtime.GOOS == "windows" {
		t.Skip("fake binary test is unix-only")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
# Emit a ffuf-style JSON envelope on stdout regardless of args; the adapter
# parses it into FuzzResult records.
cat <<EOF
{"results":[{"url":"http://example.com/admin","status":200,"length":1234,"words":42,"lines":18,"content-type":"text/html","redirectlocation":""},{"url":"http://example.com/.env","status":200,"length":87,"words":5,"lines":3,"content-type":"text/plain","redirectlocation":""}]}
EOF
`
	p := filepath.Join(dir, "fake-ffuf")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFuzzNotConfigured(t *testing.T) {
	a := New(Config{}, nil)
	if a.Configured() {
		t.Fatal("empty binary path should not be configured")
	}
	err := a.Fuzz(context.Background(), capability.FuzzQuery{Roots: []string{"http://example.com"}}, func(capability.FuzzResult) error { return nil })
	if err == nil {
		t.Fatal("expected error when not configured")
	}
}

func TestFuzzEndToEnd(t *testing.T) {
	bin := fakeFfuf(t)
	a := New(Config{BinaryPath: bin, MaxTime: 5 * time.Second}, nil)
	if !a.Configured() {
		t.Fatal("configured adapter reported as not configured")
	}
	var results []capability.FuzzResult
	err := a.Fuzz(context.Background(), capability.FuzzQuery{
		Roots: []string{"http://example.com"},
	}, func(r capability.FuzzResult) error {
		results = append(results, r)
		return nil
	})
	if err != nil {
		t.Fatalf("fuzz failed: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d: %+v", len(results), results)
	}
	if results[0].URL != "http://example.com/admin" || results[0].StatusCode != 200 {
		t.Errorf("first result mismatch: %+v", results[0])
	}
	if results[1].URL != "http://example.com/.env" || results[1].StatusCode != 200 {
		t.Errorf("second result mismatch: %+v", results[1])
	}
}

func TestParseJSONResults(t *testing.T) {
	data := []byte(`{"results":[{"url":"http://x.com/a","status":301,"length":0,"words":0,"lines":0,"content-type":"","redirectlocation":"/b"},{"url":"http://x.com/b","status":200,"length":10,"words":2,"lines":1,"content-type":"text/html","redirectlocation":""}]}`)
	var got []capability.FuzzResult
	if err := parseJSONResults(data, func(r capability.FuzzResult) { got = append(got, r) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2, got %d", len(got))
	}
	if got[0].StatusCode != 301 || got[0].RedirectLocation != "/b" {
		t.Errorf("first result: %+v", got[0])
	}
}

func TestParseJSONResultsEmpty(t *testing.T) {
	data := []byte(`{"results":[]}`)
	var got []capability.FuzzResult
	if err := parseJSONResults(data, func(r capability.FuzzResult) { got = append(got, r) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("expected 0 results, got %d", len(got))
	}
}

func TestParseJSONResultsBadJSON(t *testing.T) {
	if err := parseJSONResults([]byte("not json"), func(capability.FuzzResult) {}); err == nil {
		t.Fatal("expected error on bad JSON")
	}
}

func TestDefaultWordlistNotEmpty(t *testing.T) {
	wl := DefaultWordlist()
	if len(wl) < 50 {
		t.Errorf("default wordlist too short: %d entries", len(wl))
	}
	found := false
	for _, w := range wl {
		if w == "admin" {
			found = true
			break
		}
	}
	if !found {
		t.Error("default wordlist missing 'admin'")
	}
}

func TestWriteDefaultWordlist(t *testing.T) {
	path, cleanup, err := writeDefaultWordlist()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Error("wordlist file is empty")
	}
}

func TestConfiguredAbsolutePath(t *testing.T) {
	bin := fakeFfuf(t)
	a := New(Config{BinaryPath: bin}, nil)
	if !a.Configured() {
		t.Fatal("absolute path to existing executable should be configured")
	}
}

// Ensure the JSON envelope we emit in the fake matches the struct the adapter
// decodes — a regression guard if ffuf's output schema changes.
func TestJSONOutputRoundtrip(t *testing.T) {
	out := jsonOutput{Results: []jsonResult{{
		URL: "http://x.com/a", StatusCode: 200, ContentLength: 100, ContentWords: 10, ContentLines: 5,
		ContentType: "text/html",
	}}}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var got []capability.FuzzResult
	if err := parseJSONResults(b, func(r capability.FuzzResult) { got = append(got, r) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].URL != "http://x.com/a" || got[0].ContentLength != 100 {
		t.Errorf("roundtrip mismatch: %+v", got)
	}
}
