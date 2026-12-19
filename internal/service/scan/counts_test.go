package scan

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeStatusCountsIncludesEveryStatusAndTotal(t *testing.T) {
	got := normalizeStatusCounts(map[string]int{
		"running":   2,
		"completed": 7,
		"pausing":   1,
	})
	require.Equal(t, 2, got["running"])
	require.Equal(t, 7, got["completed"])
	require.Equal(t, 1, got["pausing"])
	require.Equal(t, 0, got["pending"])
	require.Equal(t, 0, got["failed"])
	require.Equal(t, 10, got["all"], "all includes non-tab statuses such as pausing")
}

func TestNormalizeStatusCountsEmpty(t *testing.T) {
	got := normalizeStatusCounts(nil)
	require.Zero(t, got["all"])
	require.Zero(t, got["running"])
	require.Zero(t, got["failed"])
}
