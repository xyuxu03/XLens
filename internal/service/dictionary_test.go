package service_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/rules"
)

func TestDictionaryStoreCustomOverride(t *testing.T) {
	store := rules.NewDictionaryStore(filepath.Join(t.TempDir(), "dictionaries"))
	if _, custom, err := store.Read("file-fuzz"); err != nil || custom {
		t.Fatalf("empty override = custom %v, err %v", custom, err)
	}
	content := []byte("admin\r\napi\r\ninternal\r\n")
	if err := store.Save("file-fuzz", content); err != nil {
		t.Fatal(err)
	}
	got, custom, err := store.Read("file-fuzz")
	if err != nil || !custom {
		t.Fatalf("read override = custom %v, err %v", custom, err)
	}
	if string(got) != string(content) {
		t.Fatal("dictionary content changed during save")
	}
	lines := rules.DictionaryLines(got)
	if len(lines) != 3 || lines[0] != "admin" || lines[2] != "internal" {
		t.Fatalf("unexpected dictionary lines: %#v", lines)
	}
}

func TestDictionaryValidationLimits(t *testing.T) {
	cases := [][]byte{
		{0xff, 0xfe},
		[]byte("good\x00bad"),
		[]byte(strings.Repeat("a\n", rules.MaxDictionaryLines+1)),
		[]byte(strings.Repeat("x", rules.MaxDictionaryLineBytes+1)),
	}
	for _, data := range cases {
		if err := rules.ValidateDictionary(data); !contract.IsValidation(err) {
			t.Fatalf("ValidateDictionary error = %v, want validation error", err)
		}
	}
}

func TestDictionaryRejectsUnsafeNameAndSymlink(t *testing.T) {
	root := filepath.Join(t.TempDir(), "dictionaries")
	store := rules.NewDictionaryStore(root)
	if err := store.Save("../outside", []byte("bad")); !errors.Is(err, rules.ErrRulePath) {
		t.Fatalf("unsafe name error = %v", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "file-fuzz.txt")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Read("file-fuzz"); !errors.Is(err, rules.ErrRulePath) {
		t.Fatalf("symlink override error = %v", err)
	}
}
