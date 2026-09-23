// Package dirs resolves the XLens runtime directories (config / data / logs /
// cache) following each platform's conventions, with an explicit-override and
// a portable layout. See ADR 0007.
//
// Resolution order for the root:
//  1. explicit root: --data-dir flag > XLEN_DATA_DIR env > data_dir in config
//  2. portable mode: config/ directory or xlens.yaml beside the executable
//  3. platform standard directories
//
// With an explicit or portable root, all four directories live under it:
//
//	<root>/config  <root>/data  <root>/logs  <root>/cache
package dirs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// Layout is the resolved runtime directory set.
type Layout struct {
	// Root is the explicit/portable root ("" for platform-standard layout,
	// where each directory lives in its own platform location).
	Root     string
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
	if root, ok, err := portableRoot(); err != nil {
		return nil, err
	} else if ok {
		return layoutUnder(root, true), nil
	}
	return platformLayout()
}

// layoutUnder builds the explicit/portable layout under root.
func layoutUnder(root string, portable bool) *Layout { return LayoutUnder(root, portable) }

// LayoutUnder builds a portable layout under root: config/, data/, logs/,
// cache/ all live directly beneath it (the Spring-Boot-style project
// directory used by --data-dir and the first-boot binary-side bootstrap).
func LayoutUnder(root string, portable bool) *Layout {
	return &Layout{
		Root:     root,
		Config:   filepath.Join(root, "config"),
		Data:     filepath.Join(root, "data"),
		Logs:     filepath.Join(root, "logs"),
		Cache:    filepath.Join(root, "cache"),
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

// portableRoot reports whether the executable directory contains a config/
// directory or an xlens.yaml (portable distribution marker).
func portableRoot() (string, bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", false, err
	}
	root := filepath.Dir(exe)
	if IsPortableRoot(root) {
		return root, true, nil
	}
	return "", false, nil
}

// IsPortableRoot reports whether dir carries a portable-distribution marker
// (a config/ directory or an xlens.yaml beside the binary).
func IsPortableRoot(dir string) bool {
	if dir == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "config")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "xlens.yaml")); err == nil {
		return true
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
func (l *Layout) ConfigPath() string { return filepath.Join(l.Config, AppName+".yaml") }

// ErrNoHome is returned when the user home directory cannot be determined.
var ErrNoHome = errors.New("cannot determine home directory")
