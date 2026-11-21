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
// rule files live under internal/rules-data/ relative to the package
// directory.
func TestMain(m *testing.M) {
	dataDir, err := os.MkdirTemp("", "xlens-rules-data-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dataDir)

	rulesDir := filepath.Join(dataDir, "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		panic(err)
	}
	// Copy the entire rules-data tree from the repository into the
	// temporary rules directory the loader expects.
	copyTree("../../rules-data", rulesDir)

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
