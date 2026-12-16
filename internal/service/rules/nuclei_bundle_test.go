package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBundledNucleiTemplatesParse guards the external data bundle: every YAML
// shipped under rules/nuclei must carry the metadata required by the index.
// The bundle is data, not embedded source, but its validity is still tested.
func TestBundledNucleiTemplatesParse(t *testing.T) {
	root := filepath.Join("..", "..", "..", "resources", "rules", "nuclei")
	var invalid []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".yaml" && ext != ".yml" {
			return nil
		}
		data, err := os.ReadFile(path) // #nosec G304 -- repository test data
		if err != nil {
			return err
		}
		if _, err := ParseNucleiTemplate(data); err != nil {
			rel, _ := filepath.Rel(root, path)
			invalid = append(invalid, rel+": "+err.Error())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(invalid) > 0 {
		t.Fatalf("invalid bundled nuclei templates:\n%s", strings.Join(invalid, "\n"))
	}
}
