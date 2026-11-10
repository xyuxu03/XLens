package alterx

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"

	alterxlib "github.com/projectdiscovery/alterx"
	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	"golang.org/x/net/publicsuffix"

	"github.com/xyuxu/xlens/internal/capability"
)

const (
	defaultLimit = 500000
	// Dictionary coverage is mandatory; permutation is a bounded enhancement.
	// Capping it avoids spending most of a scan resolving low-value label
	// combinations while preserving alterx's useful feedback discoveries.
	maxPermutationLimit   = 5000
	maxPermutationSamples = 64
)

type Adapter struct {
	log *slog.Logger
}

var silenceOnce sync.Once

func New(log *slog.Logger) *Adapter {
	if log == nil {
		log = slog.Default()
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	return &Adapter{log: log}
}

// boundedPermutationSamples keeps the optional alterx enhancement bounded
// even when passive sources return thousands of noisy names. Bare roots are
// always retained; remaining samples are stable across runs.
func boundedPermutationSamples(samples []string) []string {
	seen := make(map[string]bool, len(samples))
	var roots, other []string
	for _, sample := range samples {
		sample = strings.ToLower(strings.TrimSpace(sample))
		if sample == "" || seen[sample] {
			continue
		}
		seen[sample] = true
		root, err := publicsuffix.EffectiveTLDPlusOne(sample)
		if err == nil && root == sample {
			roots = append(roots, sample)
		} else {
			other = append(other, sample)
		}
	}
	sort.Strings(roots)
	sort.Strings(other)
	out := make([]string, 0, maxPermutationSamples)
	out = append(out, roots...)
	out = append(out, other...)
	if len(out) > maxPermutationSamples {
		out = out[:maxPermutationSamples]
	}
	return out
}

func (a *Adapter) Generate(ctx context.Context, q capability.GeneratorQuery, emit func(candidate string) error) error {
	if len(q.Samples) == 0 {
		return fmt.Errorf("alterx requires sample subdomains")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultLimit
	}

	// ARL-style dictionary brute (domain_brute): alterx only permutes
	// EXISTING subdomain labels, so a bare root like "1win.com" yields no
	// candidates and word-list staples (www/api/mail) never appear. For
	// every sample that IS its own registrable root, emit word.root from
	// the wordlist; the resolve stage verifies them.
	//
	// Emission is word-major (outer loop = words) so roots advance through
	// the dictionary together. Limit is a PER-ROOT dictionary budget, not a
	// shared budget: a 20k-word dictionary must run completely for every
	// authorized root in a multi-root scan. Alterx permutation retains its
	// own independent limit below.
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
		root, err := publicsuffix.EffectiveTLDPlusOne(s)
		if err != nil || root != s {
			continue // not a bare registrable root
		}
		roots = append(roots, root)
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

	permutationLimit := limit
	if permutationLimit > maxPermutationLimit {
		permutationLimit = maxPermutationLimit
	}
	opts := alterxlib.Options{
		Domains: boundedPermutationSamples(q.Samples),
		Limit:   permutationLimit,
		Enrich:  true,
	}
	if len(q.Words) > 0 {
		opts.Payloads = map[string][]string{"word": q.Words}
	}
	mutator, err := alterxlib.New(&opts)
	if err != nil {
		return fmt.Errorf("create mutator: %w", err)
	}
	ch := mutator.Execute(ctx)
	n := 0
	for candidate := range ch {
		if n >= permutationLimit {
			break
		}
		if err := emitUnique(candidate); err != nil {
			return err
		}
		n++
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}
