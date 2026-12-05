package preinit

import (
	"os"
	"path/filepath"
)

func init() {
	dir := os.Getenv("XLENS_NUCLEI_CONFIG_DIR")
	if dir == "" {
		// Engine-managed config/reporting state lives under the cache area,
		// not alongside the rule assets: <data>/cache/nuclei.
		dir = filepath.Join(".", "data", "cache", "nuclei")
	}
	_ = os.Setenv("NUCLEI_CONFIG_DIR", dir)
	_ = os.MkdirAll(dir, 0o755)
}
