package policy

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestResolveWithPolicyDefaultPrecedence(t *testing.T) {
	stored := &ScanPolicy{
		Name: "stored",
		Execution: map[string]ExecutionPolicy{
			"resolve": {Concurrency: 7, QPS: 25},
		},
		Capability: CapabilityOptions{Crawl: CrawlOptions{Depth: 3}},
	}
	pipelineDefault := &ScanPolicy{
		Execution:  map[string]ExecutionPolicy{"resolve": {Concurrency: 70}},
		Capability: CapabilityOptions{Crawl: CrawlOptions{Depth: 5}},
	}
	override := &ScanPolicy{Execution: map[string]ExecutionPolicy{"resolve": {Concurrency: 9}}}

	got, err := ResolveWithPolicyDefault(PresetNormal, stored, pipelineDefault, override)
	require.NoError(t, err)
	require.Equal(t, "stored", got.Name)
	require.Equal(t, 9, got.Execution["resolve"].Concurrency, "request override wins")
	require.Equal(t, 25.0, got.Execution["resolve"].QPS, "stored default wins over builtin preset")
	require.Equal(t, 30*time.Second, got.Execution["resolve"].Timeout, "unset fields inherit the builtin preset")
	require.Equal(t, 5, got.Capability.Crawl.Depth, "pipeline default remains above stored default")

	// The original three-layer entrypoint keeps its pipeline-default semantics.
	withoutStored, err := Resolve(PresetNormal, pipelineDefault, override)
	require.NoError(t, err)
	require.Equal(t, 9, withoutStored.Execution["resolve"].Concurrency)
	require.NotEqual(t, 25.0, withoutStored.Execution["resolve"].QPS)
	require.Equal(t, 1000.0, withoutStored.Execution["resolve"].QPS)
}
