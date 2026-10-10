package discovery

import (
	_ "embed"
	"os"
	"strings"
)

// words.txt is the embedded subdomain bruteforce wordlist (~19.7k entries,
// sourced from the public ARL/domain_2w dictionary). This replaces the prior
// ~245-word curated set that left XLens collecting 80× fewer subdomains than
// ARL. Using //go:embed keeps the single-binary deployment form intact.
//
//go:embed words.txt
var embeddedWordsRaw []byte

// defaultBruteWords is parsed once from the embedded file on first use.
var defaultBruteWords = parseEmbeddedWords()

// parseEmbeddedWords splits the embedded wordlist into lowercased, deduped
// entries (one per line, comments/blank lines skipped).
func parseEmbeddedWords() []string {
	seen := make(map[string]struct{})
	var out []string
	for _, line := range strings.Split(string(embeddedWordsRaw), "\n") {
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

// DefaultBruteWords returns the embedded bruteforce wordlist (a copy).
func DefaultBruteWords() []string {
	out := make([]string, len(defaultBruteWords))
	copy(out, defaultBruteWords)
	return out
}

// LoadBruteWords loads the bruteforce wordlist: a custom file (one word per
// line) when path is set, the embedded ~19.7k dictionary otherwise.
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
