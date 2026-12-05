package pipeline

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRuntimeCrawlTemplateUsesTypedCrawlContract(t *testing.T) {
	tmpl, ok := TemplateByName("runtime_crawl")
	require.True(t, ok)
	require.NoError(t, ValidateTemplate(tmpl))
	require.Len(t, tmpl.Stages, 1)
	stage := tmpl.Stages[0]
	require.Equal(t, CapRuntimeCrawl, stage.Capability)
	require.Equal(t, "runtime", stage.Name)
	require.Equal(t, []InputEdge{{From: TargetSetSource, Convert: "targets_to_crawl_roots"}}, stage.Inputs)

	info, ok := Capability(CapRuntimeCrawl)
	require.True(t, ok)
	require.Equal(t, InputCrawlRoots, info.Contract.Input)
	require.Equal(t, InputCrawlRecords, info.Contract.Output)
}
