// Package dictionary injects the platform dictionaries (PostgreSQL-backed,
// operator-managed) into the capability adapters at job start. It is the only
// glue between the scanner engine and the dictionary service: the subdomain
// brute generator consumes the "subdomain-brute" wordlist and the web fuzzer
// consumes the "web-dir" wordlist. No file paths, no per-policy wordlists.
package dictionary

import (
	"context"

	"github.com/xyuxu/xlens/internal/capability"
)

// Fixed dictionary names requested from the wordlist source. They match the
// single product catalog in internal/service/rules/dictionary_catalog.go.
const (
	DictionarySubdomainBrute = "subdomain-brute"
	DictionaryWebDir         = "web-dir"
	DictionaryWeakPassword   = "weak-password"
)

// WordlistSource is the platform dictionary read seam. The rules service
// implements it; tests inject fakes.
type WordlistSource interface {
	// Words returns the wordlist of one entry-family dictionary
	// ("subdomain-brute", "web-dir"). An empty list means the dictionary is
	// empty — callers skip naturally instead of failing.
	Words(ctx context.Context, name string) ([]string, error)
	// Credentials returns the username/password halves of the credential
	// family ("weak-password").
	Credentials(ctx context.Context, name string) (usernames, passwords []string, err error)
}

// Generator wraps the subdomain brute-force generator: every Generate call
// replaces the query's words with the platform "subdomain-brute" dictionary,
// so console edits apply to the next job without a restart.
type Generator struct {
	base capability.SubdomainGenerator
	src  WordlistSource
}

// NewGenerator wraps base with the dictionary source. base stays responsible
// for the expansion semantics (word×root, budgets, dedup).
func NewGenerator(base capability.SubdomainGenerator, src WordlistSource) *Generator {
	return &Generator{base: base, src: src}
}

func (g *Generator) Generate(ctx context.Context, q capability.GeneratorQuery, emit func(string) error) error {
	words, err := g.src.Words(ctx, DictionarySubdomainBrute)
	if err != nil {
		return err
	}
	// An empty dictionary clears the words: the brute stage then produces no
	// candidates and the scan continues (no hard failure on an empty list).
	q.Words = words
	if len(q.Words) == 0 {
		return nil
	}
	return g.base.Generate(ctx, q, emit)
}

// Fuzzer wraps the in-process web fuzzer: every Fuzz call injects the
// platform "web-dir" wordlist into the query (a non-empty query wordlist is
// replaced — the dictionary is the single source of truth).
type Fuzzer struct {
	base capability.WebFuzzer
	src  WordlistSource
}

// NewFuzzer wraps base with the dictionary source.
func NewFuzzer(base capability.WebFuzzer, src WordlistSource) *Fuzzer {
	return &Fuzzer{base: base, src: src}
}

func (f *Fuzzer) Configured() bool {
	if checker, ok := f.base.(interface{ Configured() bool }); ok {
		return checker.Configured()
	}
	return f.base != nil
}

func (f *Fuzzer) Fuzz(ctx context.Context, q capability.FuzzQuery, emit func(capability.FuzzResult) error) error {
	words, err := f.src.Words(ctx, DictionaryWebDir)
	if err != nil {
		return err
	}
	q.Words = words // empty clears the words: the adapter falls back to its seed list
	return f.base.Fuzz(ctx, q, emit)
}
