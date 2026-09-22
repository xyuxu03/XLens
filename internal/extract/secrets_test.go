package extract

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMineSecrets(t *testing.T) {
	src := `
		const accessKey = "AKIAIOSFODNN7EXAMPLE";
		const googleKey = "AIzaSyA1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q";
		const gh = "ghp_0123456789abcdefghijklmnopqrstuvwxyzABCD";
		const pem = "-----BEGIN RSA PRIVATE KEY-----";
		const token = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0TWs4Bc";
		const db = "postgres://admin:hunter2@db.internal.corp:5432/prod";
		const api = { api_key: "8f4d2a91c7b3e6f0a5d8" };
		fetch("http://192.168.1.10:9090/metrics");
	`
	got := mineSecrets(src, "https://x.example.com/app.js")
	kinds := map[string]Secret{}
	for _, s := range got {
		if _, dup := kinds[s.Kind]; !dup {
			kinds[s.Kind] = s
		}
	}
	for _, kind := range []string{
		"aws-access-key-id", "google-api-key", "github-token", "private-key-block",
		"jwt", "db-connection-string", "internal-url",
	} {
		if _, ok := kinds[kind]; !ok {
			t.Errorf("expected secret kind %q, got %v", kind, keysOf(kinds))
		}
	}
	if kinds["aws-access-key-id"].Value != "AKIAIOSFODNN7EXAMPLE" {
		t.Errorf("aws key value: %q", kinds["aws-access-key-id"].Value)
	}
	if kinds["aws-access-key-id"].From != "https://x.example.com/app.js" {
		t.Errorf("aws key from: %q", kinds["aws-access-key-id"].From)
	}
}

func TestMineSecretsNoFalsePositives(t *testing.T) {
	src := `
		const hash = "sha256";
		const version = "1.2.3-build-2026";
		console.log("randomstringxxxx");
		var longIdentifierNameThatLooksKeyishButIsNotAKey = 42;
	`
	got := mineSecrets(src, "https://x.example.com/app.js")
	for _, s := range got {
		t.Errorf("unexpected match kind=%q value=%q", s.Kind, s.Value)
	}
}

func TestRunSecretsOnlyJS(t *testing.T) {
	var jsBody, htmlBody bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app.js":
			jsBody = true
			_, _ = w.Write([]byte(`fetch("/api"); var k = "AKIAIOSFODNN7EXAMPLE";`))
		case "/page":
			htmlBody = true
			_, _ = w.Write([]byte(`<html><script>var k = "AKIAIOSFODNN7EXAMPLE";</script></html>`))
		}
	}))
	t.Cleanup(srv.Close)

	secrets := RunSecrets(context.Background(), srv.Client(), Request{Records: []Record{
		{URL: srv.URL + "/app.js"},
		{URL: srv.URL + "/page"},
	}})
	if !jsBody {
		t.Fatal("js body not fetched")
	}
	if htmlBody {
		t.Fatal("html page must not be fetched for secret mining")
	}
	if len(secrets) != 1 {
		t.Fatalf("expected 1 secret, got %d", len(secrets))
	}
	if secrets[0].Kind != "aws-access-key-id" {
		t.Fatalf("kind: %q", secrets[0].Kind)
	}
}

func keysOf(m map[string]Secret) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
