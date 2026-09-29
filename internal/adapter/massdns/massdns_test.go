package massdns

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeMassdns writes a shell script that mimics the real binary's CLI
// surface (stdin domain list, -r resolvers file, -o Sn answer lines).
func fakeMassdns(t *testing.T, out string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell fake only on unix")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "massdns")
	script := "#!/bin/sh\n" + out + "\n"
	require.NoError(t, os.WriteFile(p, []byte(script), 0o755))
	return p
}

func TestBulkResolveParsesHits(t *testing.T) {
	p := fakeMassdns(t, `cat > /dev/null
printf 'api.example.com. 300 IN A 93.184.216.34\n'
printf 'www.example.com. 300 IN CNAME api.example.com.\n'
printf ';; Server: 8.8.8.8:53\n'
`)
	acc := New(p, nil)
	hits, err := acc.BulkResolve(context.Background(),
		[]string{"api.example.com", "www.example.com", "nope.example.com"},
		[]string{"8.8.8.8", "1.1.1.1:53"})
	require.NoError(t, err)
	require.Contains(t, hits, "api.example.com")
	require.Equal(t, []string{"93.184.216.34"}, hits["api.example.com"])
	// CNAME-only names mark the hit without IPs (enrichment handles them).
	require.Contains(t, hits, "www.example.com")
	require.Empty(t, hits["www.example.com"])
	require.NotContains(t, hits, "nope.example.com")
}

func TestBulkResolveFailureSurfaces(t *testing.T) {
	// Unparsable output (banner only) is an error the caller falls back on.
	p := fakeMassdns(t, "cat > /dev/null; printf 'nothing parsable\\n'")
	acc := New(p, nil)
	_, err := acc.BulkResolve(context.Background(), []string{"a.example.com"}, []string{"8.8.8.8"})
	require.Error(t, err)

	// Non-zero exit surfaces with stderr context.
	p2 := fakeMassdns(t, "echo boom >&2; exit 1")
	_, err = New(p2, nil).BulkResolve(context.Background(), []string{"a.example.com"}, []string{"8.8.8.8"})
	require.ErrorContains(t, err, "boom")
}

func TestBulkResolveEmpty(t *testing.T) {
	p := fakeMassdns(t, "cat > /dev/null")
	acc := New(p, nil)
	hits, err := acc.BulkResolve(context.Background(), nil, nil)
	require.NoError(t, err)
	require.Empty(t, hits)
}

func TestWriteResolversPortDefaults(t *testing.T) {
	f, err := writeResolvers([]string{"8.8.8.8", "1.1.1.1:53", " "})
	require.NoError(t, err)
	defer os.Remove(f)
	raw, err := os.ReadFile(f)
	require.NoError(t, err)
	require.Equal(t, "8.8.8.8:53\n1.1.1.1:53\n", string(raw))
}
