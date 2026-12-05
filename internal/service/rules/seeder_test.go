package rules

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/fingerprint"
	"github.com/xyuxu/xlens/internal/rulesdata"
)

// seedSourceDir is the repository-relative path to the seed assets. Tests
// copy these into a temporary data directory so the runtime seed loader finds
// them exactly as the release package would lay them out.
const seedSourceDir = "seeds"

// seedTestLoader copies the repository's seed assets into a temporary
// <dataDir>/seeds/ directory and returns a seeds.Loader rooted there.
func seedTestLoader(t *testing.T, dataDir string) *rulesdata.Loader {
	t.Helper()
	dst := filepath.Join(dataDir, "rules")
	require.NoError(t, os.MkdirAll(dst, 0o755))
	// The rule-data assets live under internal/rules-data/ in the repo.
	// Copy the entire tree into the temporary rules directory.
	copySeedTree(t, "../../rules-data", dst)
	return rulesdata.New(dataDir, nil)
}

func copySeedTree(t *testing.T, src, dst string) {
	t.Helper()
	entries, err := os.ReadDir(src)
	require.NoError(t, err, "seed source dir %s not found", src)
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if e.IsDir() {
			require.NoError(t, os.MkdirAll(d, 0o755))
			copySeedTree(t, s, d)
			continue
		}
		data, err := os.ReadFile(s)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(d, data, 0o644))
	}
}

type memFingerprintStore struct {
	rules []fingerprint.Rule
}

func (m *memFingerprintStore) ListFingerprintRules(context.Context) ([]fingerprint.Rule, error) {
	return append([]fingerprint.Rule{}, m.rules...), nil
}

func (m *memFingerprintStore) CreateFingerprintRule(_ context.Context, rule *fingerprint.Rule) error {
	if rule.ID == "" {
		rule.ID = fmt.Sprintf("fp_test_%d", len(m.rules)+1)
	}
	m.rules = append(m.rules, *rule)
	return nil
}

func (m *memFingerprintStore) UpdateFingerprintRule(_ context.Context, rule *fingerprint.Rule) error {
	return nil
}

func (m *memFingerprintStore) DeleteFingerprintRules(context.Context, []string) (int, error) {
	return 0, nil
}

func (m *memFingerprintStore) BulkCreateFingerprintRules(_ context.Context, rules []fingerprint.Rule) (int, error) {
	n := 0
	for _, rule := range rules {
		if err := rule.Validate(); err != nil {
			continue
		}
		dup := false
		for _, existing := range m.rules {
			if existing.Name == rule.Name && existing.Pattern == rule.Pattern {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		if rule.ID == "" {
			rule.ID = fmt.Sprintf("fp_test_%d", len(m.rules)+1)
		}
		m.rules = append(m.rules, rule)
		n++
	}
	return n, nil
}

func TestSeedBuiltinRuleAssets(t *testing.T) {
	dataDir := t.TempDir()
	templateRoot := filepath.Join(dataDir, "rules", "nuclei")
	fpStore := &memFingerprintStore{}
	fps := NewFingerprintService(fpStore)
	ctx := context.Background()
	loader := seedTestLoader(t, dataDir)

	counts, err := SeedBuiltinRuleAssets(ctx, loader, templateRoot, nil, fps)
	require.NoError(t, err)
	// The unified directory carries the full upstream catalog plus our curated
	// templates. Every YAML that has an id is indexed directly in place.
	nucleiEntries, err := loader.ReadDir("nuclei")
	require.NoError(t, err)
	require.Greater(t, counts["nuclei"], 14000, "the full upstream catalog and curated templates are present")
	require.Greater(t, counts["fingerprints"], 10000, "the embedded ARL/fscan catalog must be seeded into the library")

	// The root-level curated xray ports stay passive-only by construction.
	// Upstream templates in subdirectories intentionally include active probes.
	for _, e := range nucleiEntries {
		if e.IsDir() {
			continue
		}
		raw, err := loader.ReadFile("nuclei", e.Name())
		require.NoError(t, err)
		require.NotRegexp(t, `method:\s*(POST|PUT|DELETE|PATCH)`, string(raw), e.Name())
		require.NotContains(t, string(raw), "interactsh", e.Name())
	}

	// A curated template is importable content directly from the unified root.
	raw, err := os.ReadFile(filepath.Join(templateRoot, "druid-monitor-unauth.yaml"))
	require.NoError(t, err)
	meta, err := ParseNucleiTemplate(raw)
	require.NoError(t, err)
	require.NotEmpty(t, meta.ID)

	// Re-counting on later boots is idempotent and never rewrites templates.
	counts, err = SeedBuiltinRuleAssets(ctx, loader, templateRoot, nil, fps)
	require.NoError(t, err)
	require.Positive(t, counts["nuclei"])
	raw2, err := os.ReadFile(filepath.Join(templateRoot, "druid-monitor-unauth.yaml"))
	require.NoError(t, err)
	require.Equal(t, raw, raw2)
}

func TestSeedSyncsOnPopulatedStores(t *testing.T) {
	dataDir := t.TempDir()
	// Re-install the seed loader in case a prior test overwrote the global
	// (TestMain installs one, but SeedBuiltinRuleAssets calls UseSeedAssets
	// which replaces it). Point at a fresh copy so the nuclei seeds are
	// available for this test's seedNucleiTemplates call.
	loader := seedTestLoader(t, dataDir)
	UseSeedAssets(loader)

	// The retired namespace is removed, while custom/ user content is kept.
	templateRoot := filepath.Join(dataDir, "rules", "nuclei")
	require.NoError(t, os.MkdirAll(filepath.Join(templateRoot, "custom"), 0o755))
	own := []byte("id: mine\ninfo:\n  name: mine\n  author: t\n  severity: low\nhttp: []\n")
	ownPath := filepath.Join(templateRoot, "custom", "mine.yaml")
	require.NoError(t, os.WriteFile(ownPath, own, 0o644))
	legacy := filepath.Join(templateRoot, "xlens-seeds")
	require.NoError(t, os.MkdirAll(legacy, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(legacy, "old.yaml"), own, 0o644))
	n, err := seedNucleiTemplates(templateRoot)
	require.NoError(t, err)
	require.Positive(t, n)
	require.NoDirExists(t, legacy)
	got, err := os.ReadFile(ownPath)
	require.NoError(t, err)
	require.Equal(t, own, got)

	// 指纹库：首次启动把内置语料灌入（已有操作员规则也不影响），
	// 之后以 fp_builtin_ 标记判断已初始化，重启不再重复灌入，
	// 这样删除/编辑过的内置规则不会被重新创建。
	fps := NewFingerprintService(&memFingerprintStore{rules: []fingerprint.Rule{{Name: "x", Field: "body", Pattern: "y"}}})
	n, err = seedFingerprints(context.Background(), fps)
	require.NoError(t, err)
	require.Positive(t, n)
	n2, err := seedFingerprints(context.Background(), fps)
	require.NoError(t, err)
	require.Zero(t, n2)
}
