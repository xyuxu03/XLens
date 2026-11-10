package alterx_test

import (
	"context"
	"sort"
	"testing"

	"github.com/xyuxu/xlens/internal/adapter/alterx"
	"github.com/xyuxu/xlens/internal/capability"
)

func TestProbeBareRootWithWords(t *testing.T) {
	var got []string
	err := alterx.New(nil).Generate(context.Background(), capability.GeneratorQuery{
		Samples: []string{"example.com"},
		Words:   []string{"dev", "api", "admin"},
		Limit:   50,
	}, func(c string) error { got = append(got, c); return nil })
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	sort.Strings(got)
	t.Logf("candidates(%d): %v", len(got), got)
	for _, want := range []string{"dev.example.com", "api.example.com"} {
		found := false
		for _, g := range got {
			if g == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s", want)
		}
	}
}

func TestDictionaryLimitAppliesToEveryRoot(t *testing.T) {
	words := []string{"www", "s", "forum"}
	var got []string
	err := alterx.New(nil).Generate(context.Background(), capability.GeneratorQuery{
		Samples: []string{"example.com", "example.org"},
		Words:   words,
		Limit:   len(words),
	}, func(c string) error { got = append(got, c); return nil })
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	want := make(map[string]bool, len(words)*2)
	for _, root := range []string{"example.com", "example.org"} {
		for _, word := range words {
			want[word+"."+root] = true
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d candidates, want %d: %v", len(got), len(want), got)
	}
	for _, candidate := range got {
		delete(want, candidate)
	}
	if len(want) != 0 {
		t.Fatalf("missing per-root dictionary candidates: %v", want)
	}
}

func TestPermutationOutputIsBounded(t *testing.T) {
	var got int
	err := alterx.New(nil).Generate(context.Background(), capability.GeneratorQuery{
		Samples: []string{"api.example.com", "www.example.com"},
		Words:   []string{"dev", "uat", "admin", "test"},
		Limit:   50000,
	}, func(string) error { got++; return nil })
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if got > 5000 {
		t.Fatalf("permutation output exceeded its bounded enhancement budget: %d", got)
	}
}

func TestProbeWithSampleSubdomains(t *testing.T) {
	var got []string
	err := alterx.New(nil).Generate(context.Background(), capability.GeneratorQuery{
		Samples: []string{"api.ksyun.com", "www.ksyun.com"},
		Words:   []string{"dev", "uat"},
		Limit:   50,
	}, func(c string) error { got = append(got, c); return nil })
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	t.Logf("candidates(%d): %v", len(got), got)
}
