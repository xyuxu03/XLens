package api

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func buildZip(t *testing.T, entries map[string]string) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, content := range entries {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func TestExtractZipTemplates(t *testing.T) {
	root := t.TempDir()
	zr := buildZip(t, map[string]string{
		"http/test/a.yaml":  "id: a",
		"http/test/b.yml":   "id: b",
		"http/test/c.txt":   "ignored",
		"http/test/d.yaml~": "ignored",
	})
	n, err := extractZipTemplates(zr, root)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("extracted = %d, want 2", n)
	}
	if _, err := os.Stat(filepath.Join(root, "http/test/a.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "http/test/c.txt")); !os.IsNotExist(err) {
		t.Fatal("non-yaml entry should not be written")
	}
}

func TestExtractZipTemplatesRejectsZipSlip(t *testing.T) {
	root := t.TempDir()
	zr := buildZip(t, map[string]string{"../evil.yaml": "id: evil"})
	if _, err := extractZipTemplates(zr, root); err == nil {
		t.Fatal("expected zip-slip rejection")
	}
	zr = buildZip(t, map[string]string{"/abs.yaml": "id: abs"})
	if _, err := extractZipTemplates(zr, root); err == nil {
		t.Fatal("expected absolute path rejection")
	}
}

func TestExtractZipTemplatesRequiresYAML(t *testing.T) {
	zr := buildZip(t, map[string]string{"readme.txt": "hello"})
	if _, err := extractZipTemplates(zr, t.TempDir()); err == nil {
		t.Fatal("expected 'no templates' error")
	}
}

func TestExtractZipTemplatesRejectsSymlinkParent(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "http")); err != nil {
		t.Fatal(err)
	}
	zr := buildZip(t, map[string]string{"http/escape.yaml": "id: escape"})
	if _, err := extractZipTemplates(zr, root); err == nil {
		t.Fatal("expected symlink parent rejection")
	}
	if _, err := os.Stat(filepath.Join(outside, "escape.yaml")); !os.IsNotExist(err) {
		t.Fatal("archive entry escaped through a symlink")
	}
}
