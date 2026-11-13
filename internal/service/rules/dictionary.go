package rules

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/xyuxu/xlens/internal/service/contract"
)

const (
	MaxDictionaryBytes     = 4 << 20
	MaxDictionaryLines     = 100000
	MaxDictionaryLineBytes = 4096
)

var dictionaryNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// DictionaryStore persists text overrides under <data>/dictionaries. A custom
// file replaces (rather than appends to) the embedded list in previews/exports.
type DictionaryStore struct {
	root string
}

func NewDictionaryStore(root string) *DictionaryStore {
	if strings.TrimSpace(root) == "" {
		return &DictionaryStore{}
	}
	clean := filepath.Clean(root)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	return &DictionaryStore{root: clean}
}

func (s *DictionaryStore) path(name string) (string, error) {
	if s.root == "" || s.root == "." {
		return "", contract.Invalid("dictionary root is not configured")
	}
	if !dictionaryNamePattern.MatchString(name) {
		return "", fmt.Errorf("%w: invalid dictionary name", ErrRulePath)
	}
	path := filepath.Join(s.root, name+".txt")
	if !PathWithin(s.root, path) {
		return "", fmt.Errorf("%w: invalid dictionary path", ErrRulePath)
	}
	return path, nil
}

// ValidateDictionary bounds memory/CPU use and rejects content that line-based
// scanners cannot consume predictably. Original spacing and blank lines remain
// intact; no silent cleanup is applied while saving.
func ValidateDictionary(data []byte) error {
	if len(data) > MaxDictionaryBytes {
		return contract.Invalid("dictionary exceeds the 4MB limit")
	}
	if !utf8.Valid(data) {
		return contract.Invalid("dictionary must be valid UTF-8")
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return contract.Invalid("dictionary must not contain NUL bytes")
	}
	normalized := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	lines := bytes.Split(normalized, []byte("\n"))
	if len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > MaxDictionaryLines {
		return contract.Invalid("dictionary exceeds the 100000-line limit")
	}
	for i, line := range lines {
		if len(line) > MaxDictionaryLineBytes {
			return contract.Invalid(fmt.Sprintf("dictionary line %d exceeds the 4096-byte limit", i+1))
		}
	}
	return nil
}

// DictionaryLines converts validated content to preview entries. CRLF is
// accepted and normalized for display; the final newline does not create an
// artificial empty entry.
func DictionaryLines(data []byte) []string {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// Read returns (content, true, nil) for a custom override and (nil, false,
// nil) when none exists. Invalid existing overrides are reported, not hidden
// by silently falling back to the embedded list.
func (s *DictionaryStore) Read(name string) ([]byte, bool, error) {
	path, err := s.path(name)
	if err != nil {
		return nil, false, err
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	resolved, err := resolveExisting(s.root, path)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, false, err
	}
	if info.Size() > MaxDictionaryBytes {
		return nil, false, contract.Invalid("dictionary exceeds the 4MB limit")
	}
	data, err := os.ReadFile(resolved) // #nosec G304 -- resolveExisting confines this path
	if err != nil {
		return nil, false, err
	}
	if err := ValidateDictionary(data); err != nil {
		return nil, false, err
	}
	return data, true, nil
}

func (s *DictionaryStore) Save(name string, data []byte) error {
	if err := ValidateDictionary(data); err != nil {
		return err
	}
	path, err := s.path(name)
	if err != nil {
		return err
	}
	path, err = prepareDestination(s.root, path)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, 0o644)
}
