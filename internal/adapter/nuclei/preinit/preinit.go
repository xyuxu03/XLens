package preinit

import (
	"os"
	"path/filepath"
)

func init() {
	// Engine-managed config/reporting state lives under the cache area, not
	// alongside the rule assets. The web boot path overrides this with the
	// resolved portable cache directory before nuclei starts; this default
	// keeps standalone/test invocations self-contained.
	dir := filepath.Join(".", "data", "cache", "nuclei")
	_ = os.Setenv("NUCLEI_CONFIG_DIR", dir)
	_ = os.MkdirAll(dir, 0o755)
}
