package config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "xlens.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load("")
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:8080", c.Listen)
	require.Equal(t, 8, c.Engine.DefaultConcurrency)
	require.Equal(t, 15*time.Minute, c.Engine.DefaultTimeout)
	// Audit P1-7: raw-TCP local-network backstop is on unless explicitly
	// opted out — a yaml predating the key (deployed servers) must get it too.
	require.True(t, c.Adapters.Nuclei.RestrictLocalNetwork)
}

func TestNucleiRestrictLocalNetworkOptOut(t *testing.T) {
	p := writeTemp(t, `
adapters:
  nuclei:
    restrict_local_network: false
`)
	c, err := Load(p)
	require.NoError(t, err)
	require.False(t, c.Adapters.Nuclei.RestrictLocalNetwork, "explicit opt-out honored")
}

func TestLoadFileOverride(t *testing.T) {
	p := writeTemp(t, `
listen: "0.0.0.0:9000"
engine:
  default_concurrency: 6
  capabilities:
    naabu:
      concurrency: 1
      timeout: 30m
`)
	c, err := Load(p)
	require.NoError(t, err)
	require.Equal(t, "0.0.0.0:9000", c.Listen)
	require.Equal(t, 6, c.Engine.DefaultConcurrency)
	require.Equal(t, 30*time.Minute, c.Engine.Capabilities["naabu"].Timeout)

	cc := c.Engine.For("naabu")
	require.Equal(t, 1, cc.Concurrency)
	require.Equal(t, 30*time.Minute, cc.Timeout)
	require.Equal(t, 3, cc.MaxAttempts)

	unknown := c.Engine.For("nosuch")
	require.Equal(t, 6, unknown.Concurrency)
	require.Equal(t, 15*time.Minute, unknown.Timeout)
}

func TestEnvOverride(t *testing.T) {
	t.Setenv("XLENS_DATABASE__PATH", "/tmp/env-xlens.db")
	t.Setenv("XLENS_ENGINE__DEFAULT_CONCURRENCY", "12")
	c, err := Load("")
	require.NoError(t, err)
	require.Equal(t, "/tmp/env-xlens.db", c.Database.Path)
	require.Equal(t, 12, c.Engine.DefaultConcurrency)
}

func TestValidateRejects(t *testing.T) {
	p := writeTemp(t, `
engine:
  default_concurrency: 0
`)
	_, err := Load(p)
	require.Error(t, err)
}

func TestWriteDefaultConcurrentCreationKeepsOneToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "xlens.yaml")
	const attempts = 8
	tokens := make(chan string, attempts)
	errs := make(chan error, attempts)
	var wg sync.WaitGroup
	for range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			token, err := WriteDefault(path)
			tokens <- token
			errs <- err
		}()
	}
	wg.Wait()
	close(tokens)
	close(errs)

	var winningToken string
	for token := range tokens {
		if token != "" {
			require.Empty(t, winningToken, "only one creator may win")
			winningToken = token
		}
	}
	require.NotEmpty(t, winningToken)
	errorCount := 0
	for err := range errs {
		if err != nil {
			errorCount++
		}
	}
	require.Equal(t, attempts-1, errorCount)
	cfg, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, winningToken, cfg.Token)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Zero(t, info.Mode().Perm()&0o077)
}
