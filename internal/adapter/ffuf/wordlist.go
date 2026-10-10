package ffuf

import (
	_ "embed"
	"os"
	"strings"
)

// wordlist.txt is the embedded directory/content fuzzing wordlist (~1.3k
// entries, sourced from ARL's file_top_2000 dictionary). This replaces the
// prior ~250-entry curated set, adding actuator/env, .git/config, swagger-ui,
// backup files, and other high-signal paths ARL covers. Using //go:embed keeps
// the single-binary deployment form intact.
//
//go:embed wordlist.txt
var embeddedWordlistRaw []byte

// embeddedWordlist is parsed once from the embedded file on first use.
var embeddedWordlist = parseEmbeddedWordlist()

// parseEmbeddedWordlist splits the embedded wordlist into entries (one per
// line, comments/blank lines skipped).
func parseEmbeddedWordlist() []string {
	var out []string
	for _, line := range strings.Split(string(embeddedWordlistRaw), "\n") {
		w := strings.TrimSpace(line)
		if w == "" || strings.HasPrefix(w, "#") {
			continue
		}
		out = append(out, w)
	}
	return out
}

// DefaultWordlist returns the embedded common-paths wordlist (~1.3k entries:
// admin/config panels, well-known endpoints, backup files, actuator, swagger,
// API/doc surfaces, framework-specific paths). Operators wanting deeper
// coverage point adapters.ffuf.wordlist at a SecLists file.
//
// Entries have no leading slash; ffuf substitutes them into the FUZZ keyword
// of "<root>/FUZZ".
func DefaultWordlist() []string {
	out := make([]string, len(embeddedWordlist))
	copy(out, embeddedWordlist)
	return out
}

// LoadWordlist loads a custom wordlist from path, falling back to the embedded
// default when path is empty or the file yields no entries.
func LoadWordlist(path string) ([]string, error) {
	if path == "" {
		return DefaultWordlist(), nil
	}
	b, err := os.ReadFile(path) // #nosec G304 -- operator config path
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		if w := strings.TrimSpace(line); w != "" && !strings.HasPrefix(w, "#") {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		return DefaultWordlist(), nil
	}
	return out, nil
}
