package rules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xyuxu/xlens/internal/rulesdata"
)

// TestMain installs a rule-data loader pointing at the repository's bundled
// rule assets so tests that read rules directly (cdn_seed_test.go,
// seeder_test.go) find data without relying on a full data directory. The
// rule files live under resources/rules/ relative to the repository root.
func TestMain(m *testing.M) {
	dataDir, err := os.MkdirTemp("", "xlens-rules-data-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dataDir)

	rulesDir := dataDir
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		panic(err)
	}
	// Copy the entire source rules tree from the repository into the
	// temporary data directory the loader expects.
	copyTree("../../../resources/rules", rulesDir)

	loader := rulesdata.New(dataDir, nil)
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
