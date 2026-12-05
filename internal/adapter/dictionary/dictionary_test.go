package dictionary

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// fakeSource is a WordlistSource stub.
type fakeSource struct {
	words map[string][]string
	err   error
}

func (f *fakeSource) Words(_ context.Context, name string) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.words[name], nil
}

func (f *fakeSource) Credentials(_ context.Context, _ string) ([]string, []string, error) {
	return nil, nil, nil
}

// recordingGenerator records the query it was called with.
type recordingGenerator struct {
	words [][]string
}

func (g *recordingGenerator) Generate(_ context.Context, q capability.GeneratorQuery, _ func(string) error) error {
	g.words = append(g.words, append([]string(nil), q.Words...))
	return nil
}

// recordingFuzzer records the query it was called with.
type recordingFuzzer struct {
	words [][]string
}

func (f *recordingFuzzer) Fuzz(_ context.Context, q capability.FuzzQuery, _ func(capability.FuzzResult) error) error {
	f.words = append(f.words, append([]string(nil), q.Words...))
	return nil
}

func TestGeneratorInjectsSubdomainDictionary(t *testing.T) {
	src := &fakeSource{words: map[string][]string{
		DictionarySubdomainBrute: {"www", "mail", "vpn"},
	}}
	gen := &recordingGenerator{}
	g := NewGenerator(gen, src)
	// A caller-supplied wordlist is replaced: the dictionary is the single
	// source of truth.
	require.NoError(t, g.Generate(context.Background(), capability.GeneratorQuery{Words: []string{"stale"}}, func(string) error { return nil }))
	require.Equal(t, [][]string{{"www", "mail", "vpn"}}, gen.words)
}

func TestGeneratorEmptyDictionarySkipsStage(t *testing.T) {
	src := &fakeSource{words: map[string][]string{DictionarySubdomainBrute: nil}}
	gen := &recordingGenerator{}
	g := NewGenerator(gen, src)
	require.NoError(t, g.Generate(context.Background(), capability.GeneratorQuery{Words: []string{"stale"}}, func(string) error { return nil }))
	require.Empty(t, gen.words, "an empty dictionary clears the words: the stage naturally produces nothing")
}

func TestGeneratorPropagatesSourceErrors(t *testing.T) {
	src := &fakeSource{err: errors.New("db down")}
	g := NewGenerator(&recordingGenerator{}, src)
	err := g.Generate(context.Background(), capability.GeneratorQuery{}, func(string) error { return nil })
	require.ErrorContains(t, err, "db down")
}

func TestFuzzerInjectsWebDirDictionary(t *testing.T) {
	src := &fakeSource{words: map[string][]string{
		DictionaryWebDir: {"admin", "backup"},
	}}
	fz := &recordingFuzzer{}
	f := NewFuzzer(fz, src)
	require.NoError(t, f.Fuzz(context.Background(), capability.FuzzQuery{Words: []string{"stale"}}, func(capability.FuzzResult) error { return nil }))
	require.Equal(t, [][]string{{"admin", "backup"}}, fz.words)
}

func TestFuzzerEmptyDictionaryClearsWordsForAdapterFallback(t *testing.T) {
	src := &fakeSource{words: map[string][]string{DictionaryWebDir: nil}}
	fz := &recordingFuzzer{}
	f := NewFuzzer(fz, src)
	require.NoError(t, f.Fuzz(context.Background(), capability.FuzzQuery{Words: []string{"inline"}}, func(capability.FuzzResult) error { return nil }))
	require.Equal(t, [][]string{nil}, fz.words, "empty dictionary → nil words → the adapter uses its built-in default")
}

func TestFuzzerConfiguredDelegates(t *testing.T) {
	f := NewFuzzer(&recordingFuzzer{}, &fakeSource{})
	require.True(t, f.Configured())
}
