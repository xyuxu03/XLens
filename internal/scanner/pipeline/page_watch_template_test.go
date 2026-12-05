package pipeline

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPageWatchTemplateIsValid pins the runner-internal fixed pipeline: a
// single page_fetch stage reading the ORIGINAL target set through the
// identity edge (no converter rewrites the watch URL), backed by a
// registered terminal capability.
func TestPageWatchTemplateIsValid(t *testing.T) {
	tmpl, ok := TemplateByName("page_watch")
	require.True(t, ok, "the page_watch template is required by the watch runner")
	require.NoError(t, ValidateTemplate(tmpl))
	require.Len(t, tmpl.Stages, 1)

	st := tmpl.Stages[0]
	require.Equal(t, CapPageFetch, st.Capability)
	require.Len(t, st.Inputs, 1)
	require.Equal(t, TargetSetSource, st.Inputs[0].From)
	require.Empty(t, st.Inputs[0].Convert, "the watch URL must reach the fetcher exactly as stored — no converter may rewrite it")

	cap, ok := Capability(CapPageFetch)
	require.True(t, ok, "page_fetch is a registered capability")
	require.Equal(t, InputTargets, cap.Contract.Input, "the stage consumes raw target-set records")
	require.Empty(t, cap.Contract.Output, "terminal capability: no stage output records")

	// The scheduler's auto-skip needs the capability listed the same way
	// every wired capability is.
	require.Contains(t, CapabilityNames(), CapPageFetch)
}

// TestPageWatchTemplateNeverValidatesBadSources guards the compile-time
// check: a page_fetch stage fed from a stage output instead of the target
// set is rejected (the reducer contract is target-set only).
func TestPageWatchTemplateNeverValidatesBadSources(t *testing.T) {
	tmpl, ok := TemplateByName("page_watch")
	require.True(t, ok)
	bad := tmpl
	bad.Stages = []StageTemplate{{
		Name: "page_fetch", Capability: CapPageFetch,
		Inputs: []InputEdge{{From: "http", Convert: "probe_records_to_targets"}},
	}}
	require.Error(t, ValidateTemplate(bad))
}
