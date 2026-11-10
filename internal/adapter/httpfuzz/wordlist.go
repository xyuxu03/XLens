package httpfuzz

import (
	_ "embed"
	"os"
	"strings"
)

// wordlist.txt is the embedded directory/content fuzzing wordlist (~1.3k
// entries, sourced from ARL's file_top_2000 dictionary). Keeping it embedded
// preserves the single-binary deployment form.
//
//go:embed wordlist.txt
var embeddedWordlistRaw []byte

var embeddedWordlist = parseWordlist(string(embeddedWordlistRaw))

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

// DefaultWordlist returns a copy of the embedded common-paths wordlist.
func DefaultWordlist() []string {
	out := make([]string, len(embeddedWordlist))
	copy(out, embeddedWordlist)
	return out
}

// LoadWordlist resolves the query wordlist. The value may be a file path
// (operator-managed dictionary) or an inline comma/whitespace separated list;
// empty or unreadable input falls back to the embedded list.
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
