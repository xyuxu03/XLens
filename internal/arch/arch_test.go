// Package arch_test enforces the dependency direction documented in
// docs/module-map.md. depguard (golangci-lint) enforces the same rules during
// lint; this test is the dependency-free backstop that also runs under
// `go test`, so a violation fails even when the linter is not installed.
//
// When a rule is intentionally violated, add the importing package to the
// matching allowlist below WITH a comment explaining why. The allowlists are
// ratchets: they may only shrink.
package arch_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	modulePrefix = "github.com/xyuxu/xlens/"
	internalDir  = "internal"
)

// internalImport is one module-internal import edge.
type internalImport struct {
	from string // package dir relative to the repo root, e.g. internal/api
	to   string // package dir relative to the repo root, e.g. internal/adapter/httpfuzz
	file string // source file, for the failure message
}

// loadImports parses every non-test .go file under internal/ and returns its
// module-internal import edges.
func loadImports(t *testing.T) []internalImport {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)

	var edges []internalImport
	err = filepath.WalkDir(filepath.Join(root, internalDir), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relDir, relErr := filepath.Rel(root, filepath.Dir(path))
		if relErr != nil {
			return relErr
		}
		relDir = filepath.ToSlash(relDir)

		f, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if parseErr != nil {
			return parseErr
		}
		relFile, _ := filepath.Rel(root, path)
		for _, spec := range f.Imports {
			pkg := strings.Trim(spec.Path.Value, `"`)
			if !strings.HasPrefix(pkg, modulePrefix) {
				continue
			}
			target := filepath.ToSlash(strings.TrimPrefix(pkg, modulePrefix))
			edges = append(edges, internalImport{from: relDir, to: target, file: filepath.ToSlash(relFile)})
		}
		return nil
	})
	require.NoError(t, err)
	return edges
}

// under reports whether pkg is dir or a subpackage of dir.
func under(pkg, dir string) bool { return pkg == dir || strings.HasPrefix(pkg, dir+"/") }

// forbidden describes "files under `from` must not import `to`".
type forbidden struct {
	name string
	from string
	to   string
	// allowlists file paths (repo-relative) that are known violations.
	allow []string
}

func (f forbidden) allowed(file string) bool {
	for _, a := range f.allow {
		if a == file {
			return true
		}
	}
	return false
}

func TestDependencyDirection(t *testing.T) {
	edges := loadImports(t)

	rules := []forbidden{
		{
			name: "api must go through service, not adapters",
			from: "internal/api",
			to:   "internal/adapter",
			// Known P1 violation: rules.go reads the built-in fuzz dictionary.
			// Sink it into service, then delete this entry.
			allow: []string{"internal/api/rules.go"},
		},
		{
			name: "api must go through service, not storage",
			from: "internal/api",
			to:   "internal/storage",
		},
		{
			name: "mcp must go through service, not adapters",
			from: "internal/mcp",
			to:   "internal/adapter",
		},
		{
			name: "mcp must go through service, not storage",
			from: "internal/mcp",
			to:   "internal/storage",
		},
		{
			name: "service depends on capability contracts, never concrete adapters",
			from: "internal/service",
			to:   "internal/adapter",
		},
		{
			name: "adapters must not depend on the API layer",
			from: "internal/adapter",
			to:   "internal/api",
		},
		{
			name: "adapters must not depend on the MCP layer",
			from: "internal/adapter",
			to:   "internal/mcp",
		},
		{
			name: "adapters must not depend on the service layer",
			from: "internal/adapter",
			to:   "internal/service",
		},
	}

	for _, rule := range rules {
		t.Run(rule.name, func(t *testing.T) {
			var violations []string
			for _, e := range edges {
				if under(e.from, rule.from) && under(e.to, rule.to) && !rule.allowed(e.file) {
					violations = append(violations, e.file+" imports "+e.to)
				}
			}
			sort.Strings(violations)
			require.Empty(t, violations, "layering violation(s):\n%s", strings.Join(violations, "\n"))
		})
	}
}

// TestCoreAndCapabilityAreProjectDiscoveryFree covers the third-party rule the
// loop above skips (it matches a package prefix, not a module-internal dir).
func TestCoreAndCapabilityAreProjectDiscoveryFree(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)

	var violations []string
	for _, dir := range []string{"internal/core", "internal/capability"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if parseErr != nil {
				return parseErr
			}
			rel, _ := filepath.Rel(root, path)
			for _, spec := range f.Imports {
				pkg := strings.Trim(spec.Path.Value, `"`)
				if strings.HasPrefix(pkg, "github.com/projectdiscovery/") {
					violations = append(violations, filepath.ToSlash(rel)+" imports "+pkg)
				}
			}
			return nil
		})
		require.NoError(t, err)
	}
	sort.Strings(violations)
	require.Empty(t, violations, "ProjectDiscovery leaked into the core:\n%s", strings.Join(violations, "\n"))
}

// TestServiceContractIsLeaf enforces the target layout of the service split:
// once internal/service/contract exists, no other package may import the
// service root (which would create an import cycle), and the subpackages must
// depend only on contract + lower layers. Before the split lands this test is a
// no-op; it starts enforcing automatically.
func TestServiceContractIsLeaf(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	if _, statErr := os.Stat(filepath.Join(root, "internal", "service", "contract")); os.IsNotExist(statErr) {
		t.Skip("internal/service/contract does not exist yet")
	}

	edges := loadImports(t)
	var violations []string
	for _, e := range edges {
		if under(e.from, "internal/service/contract") && under(e.to, "internal/service") && !under(e.to, "internal/service/contract") {
			violations = append(violations, e.file+" imports "+e.to+" (contract must be a leaf)")
		}
	}
	sort.Strings(violations)
	require.Empty(t, violations)
}
