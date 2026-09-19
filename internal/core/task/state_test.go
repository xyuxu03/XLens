package task

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTaskTransitions(t *testing.T) {
	valid := []struct{ from, to TaskStatus }{
		{TaskPending, TaskRunning},
		{TaskPending, TaskPlanning},
		{TaskPending, TaskCancelled},
		{TaskPlanning, TaskRunning},
		{TaskPlanning, TaskCancelled},
		{TaskRunning, TaskCancelling},
		{TaskRunning, TaskCompleted},
		{TaskRunning, TaskFailed},
		{TaskCancelling, TaskCancelled},
		{TaskCancelling, TaskCompleted},
	}
	for _, c := range valid {
		require.True(t, CanTransition(c.from, c.to), "%s -> %s", c.from, c.to)
	}
	invalid := []struct{ from, to TaskStatus }{
		{TaskCompleted, TaskRunning},
		{TaskFailed, TaskRunning},
		{TaskCancelled, TaskRunning},
		{TaskCompleted, TaskPending},
		{TaskRunning, TaskPending},
		{TaskRunning, TaskRunning},
	}
	for _, c := range invalid {
		require.False(t, CanTransition(c.from, c.to), "%s -> %s", c.from, c.to)
	}
}

func TestTerminalStatuses(t *testing.T) {
	require.True(t, TaskCompleted.Terminal())
	require.True(t, TaskCancelled.Terminal())
	require.True(t, TaskFailed.Terminal())
	require.False(t, TaskPending.Terminal())
	require.False(t, TaskRunning.Terminal())
	require.False(t, TaskCancelling.Terminal())
}
