package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/core/asset"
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

func TestAIChatExecutorScopeAndSearchIntegrity(t *testing.T) {
	ctx := context.Background()
	store := storagetest.Open(t)
	projects := project.NewProjectService(store)
	for _, id := range []string{"p1", "p2"} {
		require.NoError(t, store.CreateProject(ctx, &asset.Project{ID: id, Name: id}))
	}
	schedules := orchestration.NewScheduleService(store, store, slog.Default())
	exec := NewAIChatExecutor(intel.NewQueryService(store, store), nil, projects, nil, schedules)
	for i := 0; i < 205; i++ {
		require.NoError(t, store.UpsertAsset(ctx, &asset.Asset{
			ID: fmt.Sprintf("secret-%d", i), ProjectID: "p1", Type: asset.TypeSecret,
			Value: fmt.Sprintf("secret-sentinel-%d", i), Source: "test",
		}))
	}
	out, err := exec.Execute(ctx, "p1", "search_assets", json.RawMessage(`{"type":"secret","limit":50}`))
	require.NoError(t, err)
	var search struct {
		Total   int  `json:"total"`
		HasMore bool `json:"has_more"`
		Items   []struct {
			Value string `json:"value"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &search))
	require.Equal(t, 205, search.Total)
	require.True(t, search.HasMore)
	require.Len(t, search.Items, 50)
	require.NotContains(t, out, "secret-sentinel")
	for _, item := range search.Items {
		require.Equal(t, ai.Redacted, item.Value)
	}

	out, err = exec.Execute(ctx, "p1", "create_schedule", json.RawMessage(`{"name":"a","targets":["example.com"],"cron":"0 3 * * *"}`))
	require.NoError(t, err)
	var created struct {
		ScheduleID string `json:"schedule_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &created))
	_, err = exec.Execute(ctx, "p1", "create_schedule", json.RawMessage(`{"project_id":"p2","targets":["example.com"],"cron":"0 3 * * *"}`))
	require.ErrorIs(t, err, ai.ErrOutOfScope)
	other, err := schedules.Create(ctx, orchestration.CreateScheduleRequest{
		Name: "b", ProjectID: "p2", Targets: []string{"example.org"}, Strategy: "web", Cron: "0 4 * * *",
	})
	require.NoError(t, err)
	_, err = exec.Execute(ctx, "p1", "run_schedule", json.RawMessage(fmt.Sprintf(`{"schedule_id":%q}`, other.ID)))
	require.ErrorIs(t, err, ai.ErrOutOfScope)
	_, err = exec.Execute(ctx, "p1", "set_schedule_enabled", json.RawMessage(fmt.Sprintf(`{"schedule_id":%q,"enabled":false}`, other.ID)))
	require.ErrorIs(t, err, ai.ErrOutOfScope)
	_, err = exec.Execute(ctx, "p1", "create_project", json.RawMessage(`{"name":"escape"}`))
	require.ErrorIs(t, err, ai.ErrOutOfScope)

	out, err = exec.Execute(ctx, "p1", "list_projects", nil)
	require.NoError(t, err)
	var list struct {
		Total int `json:"total"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &list))
	require.Equal(t, 1, list.Total)
}
