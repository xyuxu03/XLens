package rules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xyuxu/xlens/internal/seeds"
)

// TestMain installs a seed loader pointing at the repository's bundled seed
// assets so tests that read seeds directly (cdn_seed_test.go, seeder_test.go)
// find data without relying on a full data directory. The seed files live
// under seeds/ relative to the package directory.
func TestMain(m *testing.M) {
	dataDir, err := os.MkdirTemp("", "xlens-rules-seeds-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dataDir)

	seedDir := filepath.Join(dataDir, "seeds")
	if err := os.MkdirAll(seedDir, 0o755); err != nil {
		panic(err)
	}
	// Copy the entire seeds/ tree from the package directory into the
	// temporary seed directory the loader expects.
	copyTree("seeds", seedDir)

	loader := seeds.New(dataDir, nil)
	UseSeedAssets(loader)
	os.Exit(m.Run())
}

func copyTree(src, dst string) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return
	}
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if e.IsDir() {
			os.MkdirAll(d, 0o755)
			copyTree(s, d)
			continue
		}
		data, err := os.ReadFile(s)
		if err != nil {
			continue
		}
		os.WriteFile(d, data, 0o644)
	}
}
