package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/service/intel"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestAIChatExecutorProjectAndScheduleTools covers the console/IM command
// surface: the AI can create projects and schedules through the same service
// layer as the UI.
func TestAIChatExecutorProjectAndScheduleTools(t *testing.T) {
	ctx := context.Background()
	store := storagetest.Open(t)
	exec := NewAIChatExecutor(
		intel.NewQueryService(store, store),
		nil,
		project.NewProjectService(store),
		nil, // ICP lookup disabled
		orchestration.NewScheduleService(store, store, slog.Default()),
	)

	out, err := exec.Execute(ctx, "", "create_project", json.RawMessage(`{
		"name": "AI 创建项目", "group": "demo", "domains": ["example.com"]
	}`))
	require.NoError(t, err)
	var created struct {
		ProjectID string `json:"project_id"`
		Seq       int    `json:"seq"`
		Name      string `json:"name"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &created))
	require.NotEmpty(t, created.ProjectID)
	require.Equal(t, "AI 创建项目", created.Name)

	out, err = exec.Execute(ctx, "", "list_projects", nil)
	require.NoError(t, err)
	var projects struct {
		Total int `json:"total"`
		Items []struct {
			ProjectID string `json:"project_id"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &projects))
	require.Equal(t, 1, projects.Total)
	require.Equal(t, created.ProjectID, projects.Items[0].ProjectID)

	// Recurring schedule requires a cron expression.
	_, err = exec.Execute(ctx, created.ProjectID, "create_schedule", json.RawMessage(`{
		"name": "夜间巡检", "targets": ["example.com"]
	}`))
	require.Error(t, err)

	out, err = exec.Execute(ctx, created.ProjectID, "create_schedule", json.RawMessage(`{
		"name": "夜间巡检", "targets": ["example.com"], "strategy": "web", "cron": "0 3 * * *"
	}`))
	require.NoError(t, err)
	var schedule struct {
		ScheduleID string `json:"schedule_id"`
		ProjectID  string `json:"project_id"`
		Enabled    bool   `json:"enabled"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &schedule))
	require.NotEmpty(t, schedule.ScheduleID)
	require.Equal(t, created.ProjectID, schedule.ProjectID)
	require.True(t, schedule.Enabled)

	out, err = exec.Execute(ctx, created.ProjectID, "set_schedule_enabled", json.RawMessage(`{
		"schedule_id": "`+schedule.ScheduleID+`", "enabled": false
	}`))
	require.NoError(t, err)
	require.Contains(t, out, `"enabled":false`)

	out, err = exec.Execute(ctx, created.ProjectID, "list_schedules", nil)
	require.NoError(t, err)
	require.Contains(t, out, schedule.ScheduleID)

	// No ICP client configured: the tool must fail clearly instead of panicking.
	_, err = exec.Execute(ctx, "", "lookup_icp", json.RawMessage(`{"domain":"example.com"}`))
	require.ErrorContains(t, err, "not configured")
}
