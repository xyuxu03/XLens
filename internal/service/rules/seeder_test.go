package rules

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/fingerprint"
	"github.com/xyuxu/xlens/internal/seeds"
)

// seedSourceDir is the repository-relative path to the seed assets. Tests
// copy these into a temporary data directory so the runtime seed loader finds
// them exactly as the release package would lay them out.
const seedSourceDir = "seeds"

// seedTestLoader copies the repository's seed assets into a temporary
// <dataDir>/seeds/ directory and returns a seeds.Loader rooted there.
func seedTestLoader(t *testing.T, dataDir string) *seeds.Loader {
	t.Helper()
	dst := filepath.Join(dataDir, "seeds")
	require.NoError(t, os.MkdirAll(dst, 0o755))
	// The seed assets live under the package directory in the repo.
	// Resolve relative to the test working directory (package root).
	copySeedTree(t, seedSourceDir, dst)
	// The fingerprint corpora (webapp.json, fscan.json) live under the
	// fingerprint package's data/ directory; copy them into the seeds
	// root so fingerprint.SetSeedLoader finds them at runtime.
	fpDataDir := filepath.Join("..", "..", "core", "fingerprint", "data")
	for _, name := range []string{"webapp.json", "fscan.json"} {
		src := filepath.Join(fpDataDir, name)
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		require.NoError(t, os.WriteFile(filepath.Join(dst, name), data, 0o644))
	}
	return seeds.New(dataDir, nil)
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
	templateRoot := filepath.Join(dataDir, "nuclei-templates")
	fpStore := &memFingerprintStore{}
	fps := NewFingerprintService(fpStore)
	ctx := context.Background()
	loader := seedTestLoader(t, dataDir)

	counts, err := SeedBuiltinRuleAssets(ctx, loader, dataDir, templateRoot, nil, fps)
	require.NoError(t, err)
	require.Equal(t, 3, counts["dictionaries"])
	// The count is the number of bundled files, not a frozen literal: adding or
	// retiring a seed must not require editing the assertion.
	nucleiEntries, err := loader.ReadDir("nuclei")
	require.NoError(t, err)
	require.Equal(t, len(nucleiEntries), counts["nuclei"], "every bundled nuclei seed must pass ParseNucleiTemplate")
	require.Greater(t, counts["fingerprints"], 10000, "the embedded ARL/fscan catalog must be seeded into the library")

	// The xray ports stay passive-only by construction: assert the invariant
	// holds for every bundled template, not just at translation time.
	entries := nucleiEntries
	for _, e := range entries {
		raw, err := loader.ReadFile("nuclei", e.Name())
		require.NoError(t, err)
		require.NotRegexp(t, `method:\s*(POST|PUT|DELETE|PATCH)`, string(raw), e.Name())
		require.NotContains(t, string(raw), "interactsh", e.Name())
	}

	// A seeded template is importable content from the engine's perspective.
	raw, err := os.ReadFile(filepath.Join(templateRoot, "xlens-seeds", "druid-monitor-unauth.yaml"))
	require.NoError(t, err)
	meta, err := ParseNucleiTemplate(raw)
	require.NoError(t, err)
	require.NotEmpty(t, meta.ID)

	// 新语义：每次启动都同步种子（幂等覆盖产品命名空间），第二次调用依然写入。
	counts, err = SeedBuiltinRuleAssets(ctx, loader, dataDir, templateRoot, nil, fps)
	require.NoError(t, err)
	require.Positive(t, counts["nuclei"])
	// 同步多次后内容仍一致（文件未被破坏）。
	raw2, err := os.ReadFile(filepath.Join(templateRoot, "xlens-seeds", "druid-monitor-unauth.yaml"))
	require.NoError(t, err)
	require.Equal(t, raw, raw2)
}

func TestSeedDictionariesSyncsBundledFiles(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "dictionaries")
	require.NoError(t, os.MkdirAll(root, 0o755))
	stale := []byte("stale\ncustom-a\ncustom-b\n")
	require.NoError(t, os.WriteFile(filepath.Join(root, "top-usernames.txt"), stale, 0o644))
	loader := seedTestLoader(t, dataDir)

	_, err := SeedBuiltinRuleAssets(context.Background(), loader, dataDir, filepath.Join(dataDir, "nuclei-templates"), nil, NewFingerprintService(&memFingerprintStore{}))
	require.NoError(t, err)

	// 产品内置字典每次启动同步（覆盖旧内容=升级推送）。
	got, err := os.ReadFile(filepath.Join(root, "top-usernames.txt"))
	require.NoError(t, err)
	require.NotEqual(t, stale, got)
}

func TestSeedSyncsOnPopulatedStores(t *testing.T) {
	dataDir := t.TempDir()
	// Re-install the seed loader in case a prior test overwrote the global
	// (TestMain installs one, but SeedBuiltinRuleAssets calls UseSeedAssets
	// which replaces it). Point at a fresh copy so the nuclei seeds are
	// available for this test's seedNucleiTemplates call.
	loader := seedTestLoader(t, dataDir)
	UseSeedAssets(loader)

	// 产品内置模板写入 xlens-seeds/ 命名空间，custom/ 里的用户内容不动。
	templateRoot := filepath.Join(dataDir, "nuclei-templates")
	require.NoError(t, os.MkdirAll(filepath.Join(templateRoot, "custom"), 0o755))
	own := []byte("id: mine\ninfo:\n  name: mine\n  author: t\n  severity: low\nhttp: []\n")
	ownPath := filepath.Join(templateRoot, "custom", "mine.yaml")
	require.NoError(t, os.WriteFile(ownPath, own, 0o644))
	n, err := seedNucleiTemplates(templateRoot)
	require.NoError(t, err)
	require.Positive(t, n)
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
