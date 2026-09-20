package preinit

import (
	"os"
	"path/filepath"
)

func init() {
	dir := os.Getenv("XLENS_NUCLEI_CONFIG_DIR")
	if dir == "" {
		dir = filepath.Join(".", "data", "nuclei")
	}
	_ = os.Setenv("NUCLEI_CONFIG_DIR", dir)
	_ = os.MkdirAll(dir, 0o755)
}
