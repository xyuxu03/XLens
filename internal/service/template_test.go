package service_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/rules"
)

const manageableTemplate = `id: xlens-test
info:
  name: XLens Test
  severity: info
  tags: test,custom
http:
  - method: GET
    path:
      - "{{BaseURL}}/"
    matchers:
      - type: status
        status: [200]
`

func TestTemplateStoreLifecycleAndFullSource(t *testing.T) {
	dataDir := t.TempDir()
	store := rules.NewTemplateStore(filepath.Join(dataDir, "nuclei-templates"))
	path, meta, err := store.Create("custom/probe.yaml", []byte(manageableTemplate))
	if err != nil {
		t.Fatal(err)
	}
	if meta.ID != "xlens-test" || !rules.PathWithin(store.Root(), path) {
		t.Fatalf("unexpected create result: %+v, %s", meta, path)
	}

	// Editable reads used to be capped at 256KiB. Keep a large, valid comment
	// block and verify the complete source survives an atomic update/read.
	largeSource := manageableTemplate + "# " + strings.Repeat("x", 300*1024) + "\n"
	if _, err := store.Update(path, []byte(largeSource)); err != nil {
		t.Fatal(err)
	}
	got, err := store.ReadManaged(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, []byte(largeSource)) {
		t.Fatalf("source truncated: got %d bytes, want %d", len(got), len(largeSource))
	}

	disabledPath, err := store.SetEnabled(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if !rules.PathWithin(store.DisabledRoot(), disabledPath) {
		t.Fatalf("disabled path escaped its root: %s", disabledPath)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("active file still exists after disable: %v", err)
	}
	restoredPath, err := store.SetEnabled(disabledPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if restoredPath != path {
		t.Fatalf("restored path = %s, want %s", restoredPath, path)
	}
	if err := store.Delete(path); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadManaged(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted template remains readable: %v", err)
	}
}

func TestTemplateStoreRejectsTraversalReadOnlyAndSymlink(t *testing.T) {
	dataDir := t.TempDir()
	managedRoot := filepath.Join(dataDir, "nuclei-templates")
	externalRoot := filepath.Join(dataDir, "community")
	if err := os.MkdirAll(externalRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	externalPath := filepath.Join(externalRoot, "external.yaml")
	if err := os.WriteFile(externalPath, []byte(manageableTemplate), 0o644); err != nil {
		t.Fatal(err)
	}
	store := rules.NewTemplateStore(managedRoot)
	if _, err := store.Update(externalPath, []byte(manageableTemplate)); !errors.Is(err, rules.ErrRuleReadOnly) {
		t.Fatalf("external update error = %v, want ErrRuleReadOnly", err)
	}
	if _, _, err := store.Create("../escape.yaml", []byte(manageableTemplate)); !errors.Is(err, rules.ErrRulePath) {
		t.Fatalf("traversal error = %v, want ErrRulePath", err)
	}

	if err := os.MkdirAll(filepath.Join(managedRoot, "custom"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(managedRoot, "custom", "link.yaml")
	if err := os.Symlink(externalPath, link); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadManaged(link); !errors.Is(err, rules.ErrRulePath) {
		t.Fatalf("symlink read error = %v, want ErrRulePath", err)
	}
	if _, _, err := rules.ReadTemplateFile([]string{externalRoot}, externalPath); err != nil {
		t.Fatalf("regular external source should remain readable: %v", err)
	}
}

func TestTemplateDryRunUsesManagedStagingDirectory(t *testing.T) {
	dataDir := t.TempDir()
	store := rules.NewTemplateStore(filepath.Join(dataDir, "nuclei-templates"))
	dir, err := store.StageDryRun([]byte(manageableTemplate))
	if err != nil {
		t.Fatal(err)
	}
	if !rules.PathWithin(store.DryRunRoot(), dir) || rules.PathWithin(store.Root(), dir) {
		t.Fatalf("unsafe staging directory: %s", dir)
	}
	staged, err := os.ReadFile(filepath.Join(dir, "template.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(staged) != manageableTemplate {
		t.Fatal("staged template differs from source")
	}
}

func TestValidateNucleiTemplate(t *testing.T) {
	invalid := strings.Replace(manageableTemplate, "http:", "unknown_protocol:", 1)
	if _, err := rules.ValidateNucleiTemplate([]byte(invalid)); !contract.IsValidation(err) {
		t.Fatalf("missing protocol error = %v", err)
	}
	if _, err := rules.ValidateNucleiTemplate([]byte("id: broken\ninfo:\n  name: Broken\n  severity: info\nhttp: [\n")); !contract.IsValidation(err) {
		t.Fatalf("invalid YAML error = %v", err)
	}
}
