package fingerprint

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xyuxu/xlens/internal/seeds"
)

// TestMain installs a seed loader pointing at the repository's bundled
// webapp.json and fscan.json so the builtin/fscan matchers have data to
// load during tests. The seed files live under data/ relative to the
// package directory (they are no longer embedded in the binary).
func TestMain(m *testing.M) {
	dataDir, err := os.MkdirTemp("", "xlens-fp-seeds-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dataDir)

	seedDir := filepath.Join(dataDir, "seeds")
	if err := os.MkdirAll(seedDir, 0o755); err != nil {
		panic(err)
	}
	// Copy the seed files from the package's data/ directory into the
	// temporary seed directory the loader expects.
	for _, name := range []string{"webapp.json", "fscan.json"} {
		src := filepath.Join("data", name)
		data, err := os.ReadFile(src)
		if err != nil {
			// Seed files may be absent in some checkouts; tests that
			// depend on them will fail with a clear assertion.
			continue
		}
		if err := os.WriteFile(filepath.Join(seedDir, name), data, 0o644); err != nil {
			panic(err)
		}
	}
	SetSeedLoader(seeds.New(dataDir, nil))
	os.Exit(m.Run())
}
