package nuclei

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSeedTemplatesLoad guards the bundled Nuclei seed corpus (hand-written
// exposure checks plus templates translated from chaitin/xray and fscan PoCs).
// The managed-template validator only checks metadata; this test runs the real
// Nuclei parser/compiler so a malformed matcher or flow fails CI instead of
// silently disappearing from scans.
func TestSeedTemplatesLoad(t *testing.T) {
	dir, err := filepath.Abs("../../service/rules/seeds/nuclei")
	require.NoError(t, err)

	a := New(Config{TemplateDirs: []string{dir}, DefaultTemplateRoot: dir}, nil)
	t.Cleanup(a.Close)

	a.mu.Lock()
	_, cached := a.engs[dirsKey([]string{dir})+"|auth:"]
	a.mu.Unlock()
	if !cached {
		_, err = a.engineFor([]string{dir}, nil)
	}
	require.NoError(t, err, "seeded nuclei templates must load with the embedded engine")
}
