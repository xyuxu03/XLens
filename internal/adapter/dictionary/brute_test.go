package dictionary

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

func collectBrute(t *testing.T, q capability.GeneratorQuery) []string {
	t.Helper()
	var out []string
	require.NoError(t, NewBrute(nil).Generate(context.Background(), q, func(c string) error {
		out = append(out, c)
		return nil
	}))
	return out
}

// TestBruteWordRootSemantics pins the pure-Go default path: word-major
// word×root emission for bare registrable roots, global dedup, and no
// candidates for non-root samples (permutation behavior is gone).
func TestBruteWordRootSemantics(t *testing.T) {
	got := collectBrute(t, capability.GeneratorQuery{
		Samples: []string{"example.com", "www.sub.example.com", "Example.COM."},
		Words:   []string{"www", "api", "www"},
	})
	require.Equal(t, []string{
		"www.example.com", "api.example.com",
	}, got, "word-major over the deduped bare roots; duplicated words collapse")
}

func TestBruteEmptyCandidatesAreNotAnError(t *testing.T) {
	// A sample that is not a bare registrable root yields no candidates —
	// the resolve stage verifies whatever remains; no permutation fallback.
	got := collectBrute(t, capability.GeneratorQuery{
		Samples: []string{"vpn.corp.example.com"},
		Words:   []string{"www"},
	})
	require.Empty(t, got)
}

// TestBruteLimitIsPerRoot mirrors the previous semantics: the limit budgets
// WORDS per root, not total candidates — a two-root scan gets both roots
// fully covered within the same word budget.
func TestBruteLimitIsPerRoot(t *testing.T) {
	got := collectBrute(t, capability.GeneratorQuery{
		Samples: []string{"a.com", "b.com"},
		Words:   []string{"w1", "w2", "w3", "w4", "w5", "w6"},
		Limit:   3,
	})
	require.Len(t, got, 6, "3 words × 2 roots: the limit is a word budget per root, not a shared cap")
	for _, root := range []string{"a.com", "b.com"} {
		require.Contains(t, got, "w1."+root)
		require.Contains(t, got, "w3."+root)
		require.NotContains(t, got, "w4."+root)
	}
}

func TestBruteRejectsInvalidWordsAndRequiresWordlist(t *testing.T) {
	got := collectBrute(t, capability.GeneratorQuery{
		Samples: []string{"example.com"},
		Words:   []string{"a/b", "with.dot", "  ", "ok"},
	})
	require.Equal(t, []string{"ok.example.com"}, got)

	require.Error(t, NewBrute(nil).Generate(context.Background(),
		capability.GeneratorQuery{Samples: []string{"example.com"}}, func(string) error { return nil }),
		"no wordlist is a caller bug")
}

func TestBruteEmitErrorAndContextCancel(t *testing.T) {
	stop := errors.New("stop")
	err := NewBrute(nil).Generate(context.Background(),
		capability.GeneratorQuery{Samples: []string{"example.com"}, Words: []string{"a", "b"}},
		func(string) error { return stop })
	require.ErrorIs(t, err, stop)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = NewBrute(nil).Generate(ctx,
		capability.GeneratorQuery{Samples: []string{"example.com"}, Words: []string{"a"}},
		func(string) error { return nil })
	require.ErrorIs(t, err, context.Canceled)
}

func TestBruteRootNormalization(t *testing.T) {
	got := collectBrute(t, capability.GeneratorQuery{
		Samples: []string{"  EXAMPLE.com/", "example.co.uk "},
		Words:   []string{"www"},
	})
	require.ElementsMatch(t, []string{"www.example.com", "www.example.co.uk"}, got)
	require.False(t, strings.ContainsAny(strings.Join(got, ","), " /"), "no whitespace or slashes leak into candidates")
}
