package fingerprint

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xyuxu/xlens/internal/rulesdata"
)

// TestMain installs a rule-data loader pointing at the repository's bundled
// webapp.json (the unified ARL+fscan fingerprint corpus) so the builtin
// matcher has data to load during tests. The merged webapp.json lives under
// internal/rules-data/fingerprints/ relative to the repository root.
func TestMain(m *testing.M) {
	dataDir, err := os.MkdirTemp("", "xlens-fp-rules-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dataDir)

	rulesDir := filepath.Join(dataDir, "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		panic(err)
	}
	// Copy the unified webapp.json from the repository's rules-data directory.
	src := filepath.Join("..", "..", "rules-data", "fingerprints", "webapp.json")
	data, err := os.ReadFile(src)
	if err != nil {
		// Rule data may be absent in some checkouts; tests that depend on
		// them will fail with a clear assertion.
	} else {
		if err := os.MkdirAll(filepath.Join(rulesDir, "fingerprints"), 0o755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(filepath.Join(rulesDir, "fingerprints", "webapp.json"), data, 0o644); err != nil {
			panic(err)
		}
	}
	SetRuleLoader(rulesdata.New(dataDir, nil))
	os.Exit(m.Run())
}
