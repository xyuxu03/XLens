// Package dirs resolves the XLens runtime directories (config / data / logs /
// cache). XLens is a single-binary, self-contained tool: by default everything
// lives under <root>/data, including the config file:
//
//	<root>/data/config.yaml
//	<root>/data/{fingerprints,cdn,dicts,nuclei}
//	<root>/data/logs/xlens.log
//	<root>/data/cache/nuclei/
//
// Dropping the binary anywhere therefore yields a self-contained tree — never
// scattered into the user's home (~/.config, ~/.local/share) or system paths
// (/var/lib). This matches the sibling Xshell product's project-dir style and
// keeps the tool portable / snapshottable as one tree.
//
// Resolution order for the root:
//  1. explicit root: --data-dir flag
//  2. portable marker beside the executable (data/config.yaml, or legacy
//     config.yaml / xlens.yaml / config/ directory)
//  3. executable directory (the default)
//
// The config file location is fixed at <root>/data/config.yaml; there is no
// alternate config path. The platform-standard layout (XDG / %AppData% /
// ~/Library) is only used as a last-resort fallback when the executable
// directory is not writable.
package dirs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// Layout is the resolved runtime directory set.
type Layout struct {
	// Root is the explicit/portable/default root ("" for the platform-standard
	// fallback, where each directory lives in its own platform location).
	Root string
	// Config is the directory that holds config.yaml. For the portable layout
	// it is <root>/data, i.e. the config file lives inside the data directory.
	Config   string
	Data     string
	Logs     string
	Cache    string
	Portable bool
}

// AppName is the per-platform application directory name.
const (
	AppName    = "xlens"
	AppNameMac = "XLens"
)

// Resolve determines the layout. explicitRoot comes from the flag/env/config
// override chain and may be empty.
func Resolve(explicitRoot string) (*Layout, error) {
	if explicitRoot != "" {
		abs, err := filepath.Abs(explicitRoot)
		if err != nil {
			return nil, err
		}
		return layoutUnder(abs, false), nil
	}
	// Default: self-contained under the executable's own directory (xshell
	// style). A portable marker beside the binary resolves to the same place.
	if exeDir, err := ExecDir(); err == nil {
		if IsPortableRoot(exeDir) || dirWritable(exeDir) {
			return layoutUnder(exeDir, true), nil
		}
	}
	// Last resort: platform-standard directories (read-only install dirs).
	return platformLayout()
}

// layoutUnder builds the explicit/portable layout under root.
func layoutUnder(root string, portable bool) *Layout { return LayoutUnder(root, portable) }

// LayoutUnder builds a portable layout under root: everything mutable lives
// under data/ (config.yaml, rules, logs, cache). This keeps the top level to
// exactly two entries: the binary and data/.
func LayoutUnder(root string, portable bool) *Layout {
	data := filepath.Join(root, "data")
	return &Layout{
		Root:     root,
		Config:   data,
		Data:     data,
		Logs:     filepath.Join(data, "logs"),
		Cache:    filepath.Join(data, "cache"),
		Portable: portable,
	}
}

// ExecDir returns the directory containing the running executable.
func ExecDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

// dirWritable reports whether dir can host the runtime tree (create/append a
// probe file). Used to decide the default executable-side root: a writable
// install directory gets the self-contained layout; a read-only one (e.g.
// /usr/bin on a locked-down host) falls back to platform-standard dirs.
func dirWritable(dir string) bool {
	if dir == "" {
		return false
	}
	f, err := os.CreateTemp(dir, ".xlens-write-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// IsPortableRoot reports whether dir carries a portable-distribution marker.
// The current layout uses data/config.yaml; legacy layouts (config.yaml /
// xlens.yaml beside the binary, or a config/ directory) are still recognized
// so an upgraded deployment resolves to the same executable-side root.
func IsPortableRoot(dir string) bool {
	if dir == "" {
		return false
	}
	for _, marker := range []string{
		filepath.Join("data", "config.yaml"),
		filepath.Join("config", "config.yaml"),
		"config",
		"config.yaml",
		"xlens.yaml",
	} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	return false
}

// platformLayout returns the per-platform standard directories.
func platformLayout() (*Layout, error) {
	switch runtime.GOOS {
	case "windows":
		appData, err := os.UserConfigDir() // %AppData%
		if err != nil {
			return nil, err
		}
		local, err := os.UserCacheDir() // %LocalAppData%
		if err != nil {
			return nil, err
		}
		base := filepath.Join(appData, AppNameMac)
		return &Layout{
			Config: base,
			Data:   filepath.Join(base, "data"),
			Logs:   filepath.Join(local, AppNameMac, "logs"),
			Cache:  filepath.Join(local, AppNameMac, "cache"),
		}, nil
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		appSupport := filepath.Join(home, "Library", "Application Support", AppNameMac)
		return &Layout{
			Config: appSupport,
			Data:   appSupport,
			Logs:   filepath.Join(home, "Library", "Logs", AppNameMac),
			Cache:  filepath.Join(home, "Library", "Caches", AppNameMac),
		}, nil
	default: // linux/bsd: XDG conventions
		configHome := xdg("XDG_CONFIG_HOME", ".config")
		dataHome := xdg("XDG_DATA_HOME", ".local/share")
		stateHome := xdg("XDG_STATE_HOME", ".local/state")
		cacheHome := xdg("XDG_CACHE_HOME", ".cache")
		return &Layout{
			Config: filepath.Join(configHome, AppName),
			Data:   filepath.Join(dataHome, AppName),
			Logs:   filepath.Join(stateHome, AppName, "logs"),
			Cache:  filepath.Join(cacheHome, AppName),
		}, nil
	}
}

// xdg resolves an XDG_* variable against home when unset or relative.
func xdg(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		if filepath.IsAbs(v) {
			return v
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), AppName)
	}
	return filepath.Join(home, fallback)
}

// Ensure creates the directories with sane permissions.
func (l *Layout) Ensure() error {
	for _, d := range []string{l.Config, l.Data, l.Logs, l.Cache} {
		if d == "" {
			continue
		}
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
	}
	return nil
}

// ConfigPath is the default config file location for this layout.
func (l *Layout) ConfigPath() string { return filepath.Join(l.Config, "config.yaml") }

// ErrNoHome is returned when the user home directory cannot be determined.
var ErrNoHome = errors.New("cannot determine home directory")
