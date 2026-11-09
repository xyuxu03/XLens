// Package dictionary applies managed dictionary overrides at job start. An
// explicit per-policy wordlist always wins; otherwise the latest atomically
// replaced file is used without restarting the process.
package dictionary

import (
	"bufio"
	"context"
	"os"
	"strings"

	"github.com/xyuxu/xlens/internal/capability"
)

type Generator struct {
	base            capability.SubdomainGenerator
	path            string
	defaultWordlist string
}

func NewGenerator(base capability.SubdomainGenerator, path, defaultWordlist string) *Generator {
	return &Generator{base: base, path: path, defaultWordlist: defaultWordlist}
}

func (g *Generator) Generate(ctx context.Context, q capability.GeneratorQuery, emit func(string) error) error {
	if strings.Join(q.Words, ",") == g.defaultWordlist {
		if words, ok := readWords(g.path); ok {
			q.Words = words
		}
	}
	return g.base.Generate(ctx, q, emit)
}

type Fuzzer struct {
	base            capability.WebFuzzer
	path            string
	defaultWordlist string
}

func NewFuzzer(base capability.WebFuzzer, path, defaultWordlist string) *Fuzzer {
	return &Fuzzer{base: base, path: path, defaultWordlist: defaultWordlist}
}

func (f *Fuzzer) Configured() bool {
	if checker, ok := f.base.(interface{ Configured() bool }); ok {
		return checker.Configured()
	}
	return f.base != nil
}

func (f *Fuzzer) Fuzz(ctx context.Context, q capability.FuzzQuery, emit func(capability.FuzzResult) error) error {
	if q.Wordlist == f.defaultWordlist {
		if _, err := os.Stat(f.path); err == nil {
			q.Wordlist = f.path
		}
	}
	return f.base.Fuzz(ctx, q, emit)
}

func readWords(path string) ([]string, bool) {
	file, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = file.Close() }()
	var words []string
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 4096)
	for scanner.Scan() {
		word := strings.TrimSpace(scanner.Text())
		if word != "" && !strings.HasPrefix(word, "#") {
			words = append(words, word)
		}
	}
	return words, len(words) > 0 && scanner.Err() == nil
}
