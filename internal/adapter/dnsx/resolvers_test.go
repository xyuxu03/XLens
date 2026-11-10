package dnsx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadSystemResolvers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resolv.conf")
	require.NoError(t, os.WriteFile(path, []byte(`
nameserver 10.20.30.40
nameserver 2001:db8::53
nameserver invalid.example
`), 0o600))
	require.Equal(t, []string{"10.20.30.40:53", "[2001:db8::53]:53"}, readSystemResolvers(path))
}

func TestReadSystemResolversDefaultsPortAndHandlesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resolv.conf")
	require.NoError(t, os.WriteFile(path, []byte("nameserver 10.20.30.40\n"), 0o600))
	require.Equal(t, []string{"10.20.30.40:53"}, readSystemResolvers(path))
	require.Empty(t, readSystemResolvers(filepath.Join(t.TempDir(), "missing")))
}

func TestExplicitResolversRemainAuthoritative(t *testing.T) {
	explicit := []string{"192.0.2.53:5353"}
	ad, err := New(Config{Resolvers: explicit}, nil)
	require.NoError(t, err)
	require.Equal(t, explicit, ad.cfg.Resolvers)
}
