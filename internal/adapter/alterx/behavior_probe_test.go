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
