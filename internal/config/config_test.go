package config

import (
	"os"
	"path/filepath"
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
	require.Equal(t, 4, c.Engine.DefaultConcurrency)
	require.Equal(t, 15*time.Minute, c.Engine.DefaultTimeout)
}

func TestLoadFileOverride(t *testing.T) {
	p := writeTemp(t, `
listen: "0.0.0.0:9000"
engine:
  default_concurrency: 8
  capabilities:
    naabu:
      concurrency: 1
      timeout: 30m
`)
	c, err := Load(p)
	require.NoError(t, err)
	require.Equal(t, "0.0.0.0:9000", c.Listen)
	require.Equal(t, 8, c.Engine.DefaultConcurrency)
	require.Equal(t, 30*time.Minute, c.Engine.Capabilities["naabu"].Timeout)

	cc := c.Engine.For("naabu")
	require.Equal(t, 1, cc.Concurrency)
	require.Equal(t, 30*time.Minute, cc.Timeout)
	require.Equal(t, 3, cc.MaxAttempts)

	unknown := c.Engine.For("nosuch")
	require.Equal(t, 8, unknown.Concurrency)
	require.Equal(t, 15*time.Minute, unknown.Timeout)
}

func TestEnvOverride(t *testing.T) {
	t.Setenv("XLENS_DATABASE__DSN", "postgres://env:pw@db:5432/x")
	t.Setenv("XLENS_ENGINE__DEFAULT_CONCURRENCY", "12")
	c, err := Load("")
	require.NoError(t, err)
	require.Equal(t, "postgres://env:pw@db:5432/x", c.Database.DSN)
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
