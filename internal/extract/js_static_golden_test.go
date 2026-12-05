package extract

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMineJSGolden pins the deterministic JS parser surface: common request
// wrappers, template literals, simple constant concatenation, query/path/body
// parameters, and value-free diagnostics for unresolved dynamic calls. The
// golden pair is the contract; runtime-like evaluation and endpoint guessing
// are deliberately absent.
func TestMineJSGolden(t *testing.T) {
	src, err := os.ReadFile("testdata/js_static_golden.js")
	require.NoError(t, err)
	want, err := os.ReadFile("testdata/js_static_golden.json")
	require.NoError(t, err)

	candidates, metadata := mineJSDetailed(string(src), "https://app.example.test/assets/app.js")
	got, err := json.MarshalIndent(struct {
		Candidates []Candidate     `json:"candidates"`
		Parse      JSParseMetadata `json:"parse"`
	}{candidates, metadata}, "", "  ")
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(got))

	// Diagnostics are fixed identifiers only: no source body or dynamic
	// expression value may ride the document result.
	for _, diagnostic := range metadata.Diagnostics {
		require.NotContains(t, diagnostic, "dynamicUrl")
		require.NotContains(t, diagnostic, "runtimeBase")
		require.NotContains(t, diagnostic, "methodAtRuntime")
	}
}
