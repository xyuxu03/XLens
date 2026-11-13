package nuclei

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// TestTemplateVariablesInDSL probes whether a template-level `variables`
// entry is visible to a DSL matcher. The PoC converter only emits DSL
// matchers that reference random variables if this holds.
func TestTemplateVariablesInDSL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "hello")
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	tpl := `id: probe-var-dsl
info:
  name: probe
  author: test
  severity: info
variables:
  r1: "hello"
http:
  - method: GET
    path:
      - "{{BaseURL}}/"
    matchers:
      - type: dsl
        dsl:
          - 'contains(body, r1)'
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte(tpl), 0o644))

	a := New(Config{TemplateDirs: []string{dir}, DefaultTemplateRoot: dir}, nil)
	t.Cleanup(a.Close)

	var found bool
	err := a.Scan(context.Background(), capability.VulnScanQuery{Targets: []string{srv.URL}}, func(v capability.VulnResult) error {
		found = true
		return nil
	})
	require.NoError(t, err)
	require.True(t, found, "template variables must be visible to DSL matchers")
}

// TestRandomTemplateVariableStableAcrossRequestAndMatcher verifies that a
// template variable rendered into the request is the same value the DSL
// matcher sees. Converted PoCs rely on this for random payloads.
func TestRandomTemplateVariableStableAcrossRequestAndMatcher(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, r.URL.RawQuery)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	tpl := `id: probe-rand-dsl
info:
  name: probe
  author: test
  severity: info
variables:
  r1: "{{rand_base(12)}}"
http:
  - method: GET
    path:
      - "{{BaseURL}}/?echo={{r1}}"
    matchers:
      - type: dsl
        dsl:
          - 'contains(body, r1)'
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte(tpl), 0o644))

	a := New(Config{TemplateDirs: []string{dir}, DefaultTemplateRoot: dir}, nil)
	t.Cleanup(a.Close)

	var found bool
	err := a.Scan(context.Background(), capability.VulnScanQuery{Targets: []string{srv.URL}}, func(v capability.VulnResult) error {
		found = true
		return nil
	})
	require.NoError(t, err)
	require.True(t, found, "random template variable must be stable between request and matcher")
}

// TestRandomArithmeticMatcher verifies the converter's arithmetic rewrite:
// xray `string(r1 + r2)` becomes to_string(to_number(r1) + to_number(r2)),
// which must equal the integer sum the target echoes back.
func TestRandomArithmeticMatcher(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, _ := strconv.Atoi(r.URL.Query().Get("a"))
		b, _ := strconv.Atoi(r.URL.Query().Get("b"))
		_, _ = fmt.Fprintf(w, "result=%d", a+b)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	tpl := `id: probe-rand-arith
info:
  name: probe
  author: test
  severity: info
variables:
  r1: "{{rand_int(100,200)}}"
  r2: "{{rand_int(300,400)}}"
http:
  - method: GET
    path:
      - "{{BaseURL}}/?a={{r1}}&b={{r2}}"
    matchers-condition: and
    matchers:
      - type: dsl
        dsl:
          - 'contains(body, to_string(to_number(r1) + to_number(r2)))'
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte(tpl), 0o644))

	a := New(Config{TemplateDirs: []string{dir}, DefaultTemplateRoot: dir}, nil)
	t.Cleanup(a.Close)

	var found bool
	err := a.Scan(context.Background(), capability.VulnScanQuery{Targets: []string{srv.URL}}, func(v capability.VulnResult) error {
		found = true
		return nil
	})
	require.NoError(t, err)
	require.True(t, found, "integer arithmetic on random variables must match the echoed sum")
}
