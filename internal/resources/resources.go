// Package resources embeds the nuclei template bundle (a gzipped tarball
// produced by tools/respack during `make release`) and releases it to the
// data directory on first boot. The version stamp is the tarball's SHA-256,
// so re-extraction happens only when the embedded bundle changes (ADR 0007).
// A committed `.placeholder` marker keeps `go:embed` (and `make build`)
// working without the packed bundle.
package resources

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

//go:embed all:assets
var assetsFS embed.FS

const (
	bundleName = "assets/templates.tar.gz"
	stampName  = "assets/templates.stamp"
)

// Bundle describes the embedded template bundle.
type Bundle struct {
	// Version is the bundle content hash (empty when not packed).
	Version string
	// Size of the packed tarball.
	Size int64
	// Packed reports whether a real bundle is embedded.
	Packed bool
}

// Inspect returns the embedded bundle metadata.
func Inspect() Bundle {
	data, err := assetsFS.ReadFile(bundleName)
	if err != nil || len(data) == 0 {
		// Only the committed .placeholder marker is embedded (no packed
		// bundle): treat as unpacked.
		return Bundle{}
	}
	if strings.Contains(string(data), "placeholder") {
		return Bundle{}
	}
	sum := sha256.Sum256(data)
	return Bundle{Version: hex.EncodeToString(sum[:8]), Size: int64(len(data)), Packed: true}
}

// templatesDir is the release destination: <data>/resources/nuclei-templates/<version>.
func templatesDir(dataDir, version string) string {
	return filepath.Join(dataDir, "resources", "nuclei-templates", version)
}

// Ensure releases the embedded bundle into dataDir when the installed stamp
// differs. It returns the released templates directory, or "" when no bundle
// is embedded.
func Ensure(dataDir string) (string, error) {
	b := Inspect()
	if !b.Packed {
		return "", nil
	}
	dst := templatesDir(dataDir, b.Version)
	stamp := filepath.Join(dst, ".stamp")
	if existing, err := os.ReadFile(stamp); err == nil && string(existing) == b.Version { //nolint:gosec // stamp under our data dir
		return dst, nil // already released
	}
	if err := os.RemoveAll(dst); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dst, 0o750); err != nil {
		return "", err
	}
	data, err := assetsFS.ReadFile(bundleName)
	if err != nil {
		return "", err
	}
	if err := extractTarGz(data, dst); err != nil {
		return "", fmt.Errorf("extract templates: %w", err)
	}
	if err := os.WriteFile(stamp, []byte(b.Version), 0o600); err != nil {
		return "", err
	}
	return dst, nil
}

// extractTarGz unpacks a gzipped tarball into dst, guarding against path
// traversal entries.
func extractTarGz(data []byte, dst string) error {
	gz, err := gzip.NewReader(strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		clean, err := secureJoin(dst, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(clean, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(clean), 0o750); err != nil {
				return err
			}
			f, err := os.OpenFile(clean, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // clean is traversal-guarded
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil { //nolint:gosec // tar sizes bounded by embedded bundle
				_ = f.Close()
				return err
			}
			_ = f.Close()
		default:
			// symlinks etc. are skipped for safety
		}
	}
}

// secureJoin refuses entries escaping dst.
func secureJoin(dst, name string) (string, error) {
	clean := filepath.Clean("/" + name) // absolute-ize, strips ../
	joined := filepath.Join(dst, clean)
	rel, err := filepath.Rel(dst, joined)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("unsafe path in bundle: %s", name)
	}
	return joined, nil
}
