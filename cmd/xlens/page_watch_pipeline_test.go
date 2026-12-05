package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/pipeline"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/target"
)

// TestPageWatchScanPlansThroughPlanner is the runner contract in one test:
// the fixed page_watch pipeline a due watch is fired with plans cleanly for
// a single URL target — one page_fetch stage over the original target set,
// executed as a fixed recipe, never a second job path.
func TestPageWatchScanPlansThroughPlanner(t *testing.T) {
	pl := planner.New(mapcidr.New())
	targets, skipped := target.Parse([]string{"https://example.com/watched?z=1"})
	require.Empty(t, skipped)
	require.Len(t, targets, 1)
	require.Equal(t, model.TargetURL, targets[0].Type)

	plan, err := pl.Plan(planner.Request{
		ProjectID: "p1",
		Name:      "page watch: https://example.com/watched?z=1",
		Targets:   targets,
		Preset:    "normal",
		Pipeline:  "page_watch",
		Origin:    "inline",
	})
	require.NoError(t, err)
	require.False(t, plan.RequiresConfirmation)
	require.NotNil(t, plan.Scan)
	require.Equal(t, "page_watch", plan.Scan.Pipeline)
	require.Len(t, plan.Stages, 1)
	require.Equal(t, "page_fetch", plan.Stages[0].Capability)
	require.Len(t, plan.Stages[0].Inputs, 1)
	require.Equal(t, pipeline.TargetSetSource, plan.Stages[0].Inputs[0].From,
		"the stage materializes directly from the original target set")
	require.Len(t, plan.Targets, 1)
	require.Equal(t, targets[0].Value, plan.Targets[0].Value, "the watch URL reaches the fetcher exactly as the watch normalized it")
}
