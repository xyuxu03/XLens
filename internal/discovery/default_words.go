package discovery

import (
	"os"
	"strings"
	"sync"

	"github.com/xyuxu/xlens/internal/rulesdata"
)

// words.txt is the subdomain bruteforce wordlist (~19.7k entries, sourced
// from the public ARL/domain_2w dictionary). It is loaded from
// <data>/seeds/words.txt at runtime; it is no longer embedded. A missing
// file degrades to an empty wordlist (subdomain brute is skipped).

const wordsSeedPath = "dicts/brute-words.txt"

var (
	wordsLoader    *rulesdata.Loader
	defaultWordsMu = &sync.Mutex{}
	defaultWords   []string
)

// SetRuleLoader installs the rule-data loader for the discovery package.
func SetRuleLoader(loader *rulesdata.Loader) {
	wordsLoader = loader
	defaultWordsMu.Lock()
	defaultWords = nil // reparse on next use
	defaultWordsMu.Unlock()
}

// loadWords reads and parses the wordlist from the seed loader.
func loadWords() []string {
	defaultWordsMu.Lock()
	defer defaultWordsMu.Unlock()
	if defaultWords != nil {
		return defaultWords
	}
	if wordsLoader == nil {
		return nil
	}
	data, err := wordsLoader.ReadFile(wordsSeedPath)
	if err != nil || data == nil {
		return nil
	}
	defaultWords = parseEmbeddedWords(string(data))
	return defaultWords
}

// parseEmbeddedWords splits the wordlist into lowercased, deduped
// entries (one per line, comments/blank lines skipped).
func parseEmbeddedWords(raw string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		w := strings.ToLower(strings.TrimSpace(line))
		if w == "" || strings.HasPrefix(w, "#") {
			continue
		}
		if _, ok := seen[w]; ok {
			continue
		}
		seen[w] = struct{}{}
		out = append(out, w)
	}
	return out
}

// DefaultBruteWords returns the bruteforce wordlist (a copy).
func DefaultBruteWords() []string {
	words := loadWords()
	out := make([]string, len(words))
	copy(out, words)
	return out
}

// LoadBruteWords loads the bruteforce wordlist: a custom file (one word per
// line) when path is set, the seed dictionary otherwise.
func LoadBruteWords(path string) ([]string, error) {
	if path == "" {
		return DefaultBruteWords(), nil
	}
	b, err := os.ReadFile(path) // #nosec G304 -- operator-supplied config path, not scan input
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		if w := strings.ToLower(strings.TrimSpace(line)); w != "" && !strings.HasPrefix(w, "#") {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		return DefaultBruteWords(), nil
	}
	return out, nil
}
