package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadTargetsCommentsAndDedup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "targets.txt")
	content := "# comment\n\nexample.com\nexample.com # duplicate\nhttps://app.example.com/path\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readTargets(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"example.com", "https://app.example.com/path"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestProjectScope(t *testing.T) {
	domains, cidrs := projectScope([]string{
		"example.com",
		"https://app.example.com/login",
		"10.0.0.1",
		"192.168.0.0/24",
	})
	if len(domains) != 2 {
		t.Fatalf("domains = %v, want 2 entries", domains)
	}
	if domains[0] != "app.example.com" || domains[1] != "example.com" {
		t.Fatalf("domains = %v", domains)
	}
	if len(cidrs) != 2 || cidrs[0] != "10.0.0.1/32" || cidrs[1] != "192.168.0.0/24" {
		t.Fatalf("cidrs = %v", cidrs)
	}
}

func TestSanitizeName(t *testing.T) {
	cases := map[string]string{
		"https://app.example.com/path": "https___app.example.com_path",
		"...":                          "target",
		"":                             "target",
	}
	for in, want := range cases {
		if got := sanitizeName(in); got != want {
			t.Errorf("sanitizeName(%q) = %q, want %q", in, got, want)
		}
	}
}
