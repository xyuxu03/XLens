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
	require.Equal(t, filepath.Join(l.Root, "data"), l.Config)
	require.Equal(t, filepath.Join(l.Root, "data"), l.Data)
	require.Equal(t, filepath.Join(l.Root, "data", "logs"), l.Logs)
	require.Equal(t, filepath.Join(l.Root, "data", "cache"), l.Cache)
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

	withDataYaml := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(withDataYaml, "data"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(withDataYaml, "data", "config.yaml"), []byte("listen: :9\n"), 0o644))
	require.True(t, IsPortableRoot(withDataYaml))

	withYaml := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(withYaml, "config.yaml"), []byte("listen: :9\n"), 0o644))
	require.True(t, IsPortableRoot(withYaml), "legacy marker still recognized")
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

	// platformLayout is the read-only-install fallback; Resolve("") prefers
	// the executable-side self-contained layout, so test the fallback directly.
	l, err := platformLayout()
	require.NoError(t, err)
	require.Empty(t, l.Root)
	require.Equal(t, filepath.Join(home, "cfg", "xlens"), l.Config)
	require.Equal(t, filepath.Join(home, ".local/share/xlens"), l.Data)
	require.Equal(t, filepath.Join(home, ".local/state/xlens/logs"), l.Logs)
	require.Equal(t, filepath.Join(home, ".cache/xlens"), l.Cache)
}

// TestResolveDefaultsToExecutableDir: with no explicit root, XLens is
// self-contained under the running executable's directory (xshell style) —
// never scattered into the user home.
func TestResolveDefaultsToExecutableDir(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)
	exeDir := filepath.Dir(exe)

	l, err := Resolve("")
	require.NoError(t, err)
	// The test binary runs from a writable temp dir, so the default applies.
	if l.Root != "" {
		require.Equal(t, exeDir, l.Root)
		require.Equal(t, filepath.Join(exeDir, "data"), l.Data)
		require.Equal(t, filepath.Join(exeDir, "data"), l.Config)
		require.Equal(t, filepath.Join(exeDir, "data", "logs"), l.Logs)
		require.Equal(t, filepath.Join(exeDir, "data", "cache"), l.Cache)
	}
}

func TestDirWritable(t *testing.T) {
	require.True(t, dirWritable(t.TempDir()))
	require.False(t, dirWritable(""))
	require.False(t, dirWritable(filepath.Join(t.TempDir(), "does-not-exist")))
}

func TestConfigPath(t *testing.T) {
	l, err := Resolve("/srv/xlens")
	require.NoError(t, err)
	require.Equal(t, "/srv/xlens/data/config.yaml", l.ConfigPath())
}

func TestInstanceLockIsExclusiveAndReleased(t *testing.T) {
	dir := t.TempDir()
	first, err := AcquireInstanceLock(dir)
	require.NoError(t, err)
	_, err = AcquireInstanceLock(dir)
	require.ErrorIs(t, err, ErrInstanceLocked)
	require.NoError(t, first.Close())
	second, err := AcquireInstanceLock(dir)
	require.NoError(t, err)
	require.NoError(t, second.Close())
}

func TestCheckPrivatePermissionsDoesNotChmod(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix mode bits")
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("secret"), 0o644))
	issues := CheckPrivatePermissions(path, filepath.Join(filepath.Dir(path), "missing-wal"))
	require.Len(t, issues, 1)
	require.Equal(t, path, issues[0].Path)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o644), info.Mode().Perm(), "check must not modify the real file")
}
