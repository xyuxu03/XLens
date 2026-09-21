package dirs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExplicitRootLayout(t *testing.T) {
	l, err := Resolve(t.TempDir())
	require.NoError(t, err)
	require.False(t, l.Portable)
	require.Equal(t, filepath.Join(l.Root, "config"), l.Config)
	require.Equal(t, filepath.Join(l.Root, "data"), l.Data)
	require.Equal(t, filepath.Join(l.Root, "logs"), l.Logs)
	require.Equal(t, filepath.Join(l.Root, "cache"), l.Cache)
	require.NoError(t, l.Ensure())
	_, err = os.Stat(l.Data)
	require.NoError(t, err)
}

func TestIsPortableRoot(t *testing.T) {
	empty := t.TempDir()
	require.False(t, IsPortableRoot(empty))

	withConf := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(withConf, "config"), 0o755))
	require.True(t, IsPortableRoot(withConf))

	withYaml := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(withYaml, "xlens.yaml"), []byte("listen: :9\n"), 0o644))
	require.True(t, IsPortableRoot(withYaml))
}

func TestPortableLayoutUnderMarker(t *testing.T) {
	// Resolve with the explicit chain disabled picks the portable root when
	// the marker sits in the process working tree — emulate by chdir into a
	// marker dir with an executable-less detection: portableRoot uses
	// os.Executable, so we test layoutUnder + marker instead.
	root := t.TempDir()
	require.True(t, IsPortableRoot(func() string {
		require.NoError(t, os.MkdirAll(filepath.Join(root, "config"), 0o755))
		return root
	}()))
	l := layoutUnder(root, true)
	require.True(t, l.Portable)
	require.Equal(t, filepath.Join(root, "data"), l.Data)
}

func TestPlatformLayoutLinuxXDG(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")

	l, err := Resolve("")
	require.NoError(t, err)
	require.Empty(t, l.Root)
	require.False(t, l.Portable)
	require.Equal(t, filepath.Join(home, "cfg", "xlens"), l.Config)
	require.Equal(t, filepath.Join(home, ".local/share/xlens"), l.Data)
	require.Equal(t, filepath.Join(home, ".local/state/xlens/logs"), l.Logs)
	require.Equal(t, filepath.Join(home, ".cache/xlens"), l.Cache)
}

func TestConfigPath(t *testing.T) {
	l, err := Resolve("/srv/xlens")
	require.NoError(t, err)
	require.Equal(t, "/srv/xlens/config/xlens.yaml", l.ConfigPath())
}
