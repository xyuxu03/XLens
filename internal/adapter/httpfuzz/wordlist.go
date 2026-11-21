package httpfuzz

import (
	"os"
	"strings"
	"sync"

	"github.com/xyuxu/xlens/internal/rulesdata"
)

// wordlist.txt is the directory/content fuzzing wordlist (~1.3k entries,
// sourced from ARL's file_top_2000 dictionary). It is loaded from
// <data>/seeds/wordlist.txt at runtime; it is no longer embedded. A missing
// file degrades to an empty wordlist (fuzz is skipped).

const wordlistSeedPath = "dicts/fuzz-paths.txt"

var (
	wordlistLoader *rulesdata.Loader
	wordlistMu     sync.Mutex
	cachedWordlist []string
)

// SetRuleLoader installs the rule-data loader for the httpfuzz package.
func SetRuleLoader(loader *rulesdata.Loader) {
	wordlistLoader = loader
	wordlistMu.Lock()
	cachedWordlist = nil
	wordlistMu.Unlock()
}

func loadWordlist() []string {
	wordlistMu.Lock()
	defer wordlistMu.Unlock()
	if cachedWordlist != nil {
		return cachedWordlist
	}
	if wordlistLoader == nil {
		return nil
	}
	data, err := wordlistLoader.ReadFile(wordlistSeedPath)
	if err != nil || data == nil {
		return nil
	}
	cachedWordlist = parseWordlist(string(data))
	return cachedWordlist
}

func parseWordlist(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		w := strings.TrimSpace(line)
		if w == "" || strings.HasPrefix(w, "#") {
			continue
		}
		out = append(out, w)
	}
	return out
}

// DefaultWordlist returns a copy of the common-paths wordlist.
func DefaultWordlist() []string {
	words := loadWordlist()
	out := make([]string, len(words))
	copy(out, words)
	return out
}

// LoadWordlist resolves the query wordlist. The value may be a file path
// (operator-managed dictionary) or an inline comma/whitespace separated list;
// empty or unreadable input falls back to the seed wordlist.
func LoadWordlist(spec string) []string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return DefaultWordlist()
	}
	if fi, err := os.Stat(spec); err == nil && !fi.IsDir() {
		raw, err := os.ReadFile(spec) // #nosec G304 -- operator-configured wordlist
		if err == nil {
			if words := parseWordlist(string(raw)); len(words) > 0 {
				return words
			}
		}
	}
	if strings.ContainsAny(spec, ",\n \t") {
		var out []string
		for _, f := range strings.FieldsFunc(spec, func(r rune) bool {
			return r == ',' || r == '\n' || r == ' ' || r == '\t'
		}) {
			if f = strings.TrimSpace(f); f != "" && !strings.HasPrefix(f, "#") {
				out = append(out, f)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return DefaultWordlist()
}
