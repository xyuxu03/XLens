// brute.go is the pure-Go subdomain brute-force generator: word×root
// dictionary expansion only (no permutation engine). Semantics are the
// platform's historical brute contract — word-major emission, per-root word
// budget, global dedup.
package dictionary

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/xyuxu/xlens/internal/capability"
)

// defaultBruteLimit caps the per-root dictionary budget when the query does
// not carry one. A 20k-word dictionary must still run completely for every
// authorized root in a multi-root scan.
const defaultBruteLimit = 500000

// Brute generates word.root candidates for every sample that is its own
// registrable root. It implements capability.SubdomainGenerator and is the
// DEFAULT brute path; permutation engines are no longer wired in.
type Brute struct {
	log *slog.Logger
}

func NewBrute(log *slog.Logger) *Brute {
	if log == nil {
		log = slog.Default()
	}
	return &Brute{log: log}
}

// Generate emits word×root candidates. Samples provides the bare
// registrable roots, Words the dictionary, Limit is a PER-ROOT word budget
// (not a shared budget), and emission is word-major so roots advance
// through the dictionary together.
func (b *Brute) Generate(ctx context.Context, q capability.GeneratorQuery, emit func(candidate string) error) error {
	if len(q.Words) == 0 {
		return fmt.Errorf("brute generator requires a wordlist")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultBruteLimit
	}

	seen := make(map[string]struct{}, len(q.Words))
	emitUnique := func(c string) error {
		if c == "" {
			return nil
		}
		if _, ok := seen[c]; ok {
			return nil
		}
		seen[c] = struct{}{}
		return emit(c)
	}
	var roots []string
	for _, s := range q.Samples {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			continue
		}
		// Samples can carry path/query debris; a root must be a bare
		// hostname before the eTLD+1 check.
		if i := strings.IndexAny(s, "/?#"); i >= 0 {
			s = s[:i]
		}
		s = strings.TrimSuffix(s, ".")
		if s == "" || !strings.Contains(s, ".") {
			continue
		}
		root, err := publicsuffix.EffectiveTLDPlusOne(s)
		if err != nil || root != s {
			continue // not a bare registrable root: nothing to expand
		}
		roots = append(roots, root)
	}
	if len(roots) == 0 {
		if b.log != nil {
			b.log.Debug("brute generator: no bare registrable roots in samples")
		}
		return ctx.Err()
	}
	usedWords := 0
	for _, w := range q.Words {
		if usedWords >= limit {
			break
		}
		w = strings.ToLower(strings.TrimSpace(w))
		if w == "" || strings.ContainsAny(w, "./") {
			continue
		}
		for _, r := range roots {
			if err := emitUnique(w + "." + r); err != nil {
				return err
			}
		}
		usedWords++
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}
