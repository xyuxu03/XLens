package httpfuzz

import (
	"strings"
	"sync"

	"github.com/xyuxu/xlens/internal/rulesdata"
)

// wordlist.txt is the directory/content fuzzing wordlist (~1.3k entries,
// sourced from ARL's file_top_2000 dictionary). It is loaded from
// <data>/rules/dicts/fuzz-paths.txt at runtime; it is no longer embedded.
// It is the ADAPTER fallback only: the platform "web-dir" dictionary rides
// the query (FuzzQuery.Words) and wins whenever it is non-empty.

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

// DefaultWordlist returns a copy of the common-paths wordlist — the fallback
// for queries without dictionary words.
func DefaultWordlist() []string {
	words := loadWordlist()
	out := make([]string, len(words))
	copy(out, words)
	return out
}
