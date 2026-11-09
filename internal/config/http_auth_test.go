package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHTTPAuthConfig(t *testing.T) {
	c, err := Load("")
	require.NoError(t, err)
	require.False(t, c.HTTPAuth.Enabled)
	require.Equal(t, "Restricted", c.HTTPAuth.Realm)

	p := writeTemp(t, `
http_auth:
  enabled: true
  username: operator
  password: secret
  realm: Private
`)
	c, err = Load(p)
	require.NoError(t, err)
	require.True(t, c.HTTPAuth.Enabled)
	require.Equal(t, "operator", c.HTTPAuth.Username)
	require.Equal(t, "secret", c.HTTPAuth.Password)
	require.Equal(t, "Private", c.HTTPAuth.Realm)
}

func TestHTTPAuthRequiresCredentialsWhenEnabled(t *testing.T) {
	p := writeTemp(t, `
http_auth:
  enabled: true
  username: operator
`)
	_, err := Load(p)
	require.ErrorContains(t, err, "http_auth.username and http_auth.password are required")
}

func TestHTTPAuthEnvironmentOverride(t *testing.T) {
	t.Setenv("XLENS_HTTP_AUTH__ENABLED", "true")
	t.Setenv("XLENS_HTTP_AUTH__USERNAME", "env-user")
	t.Setenv("XLENS_HTTP_AUTH__PASSWORD", "env-secret")
	c, err := Load("")
	require.NoError(t, err)
	require.True(t, c.HTTPAuth.Enabled)
	require.Equal(t, "env-user", c.HTTPAuth.Username)
	require.Equal(t, "env-secret", c.HTTPAuth.Password)
}
