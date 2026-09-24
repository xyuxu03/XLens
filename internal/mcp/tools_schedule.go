package mcp

import (
	"context"
	"errors"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
)

// registerScheduleTools registers the periodic-schedule tools (M11): agents
// can set up recurring recon (daily/weekly full discovery) and manage runs.
func registerScheduleTools(s *mcp.Server, svc *service.Services) {
	need := func() (*service.ScheduleService, error) {
		if svc.Schedules == nil {
			return nil, errors.New("schedule store not configured")
		}
		return svc.Schedules, nil
	}

	type listSchedulesIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"filter by project (full id or seq)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_schedules", Description: "List periodic scan schedules with their next/last run and last run error."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listSchedulesIn) (*mcp.CallToolResult, any, error) {
			ss, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			lst, err := ss.List(ctx, in.ProjectID)
			return toolOut(listOut("schedules", lst), err)
		})

	type scheduleRefIn struct {
		ScheduleRef string `json:"schedule_ref" jsonschema:"schedule id (sched_<uuid>) or public seq number"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_schedule", Description: "Get a schedule by id/seq."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scheduleRefIn) (*mcp.CallToolResult, any, error) {
			ss, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ss.Get(ctx, in.ScheduleRef))
		})

	type createScheduleIn struct {
		ProjectID string   `json:"project_id" jsonschema:"full id (proj_<uuid>) or public seq"`
		Name      string   `json:"name,omitempty"`
		Strategy  string   `json:"strategy,omitempty" jsonschema:"discovery strategy (subdomain|web|network|full|tls|vuln); set strategy or pipeline"`
		Pipeline  string   `json:"pipeline,omitempty" jsonschema:"builtin or user-defined pipeline name; set strategy or pipeline"`
		Preset    string   `json:"preset,omitempty" jsonschema:"stealth|normal|aggressive|custom"`
		Targets   []string `json:"targets"`
		Cron      string   `json:"cron" jsonschema:"5-field cron (minute hour day-of-month month day-of-week), e.g. \"0 3 * * *\" = daily 03:00"`
		Enabled   *bool    `json:"enabled,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "create_schedule", Description: "Create a periodic scan schedule. Fires a normal scan on the cron (full scope/egress enforcement); over-budget expansions are pre-authorized."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createScheduleIn) (*mcp.CallToolResult, any, error) {
			ss, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ss.Create(ctx, service.CreateScheduleRequest{
				ProjectID: in.ProjectID, Name: in.Name, Strategy: in.Strategy, Pipeline: in.Pipeline,
				Preset: in.Preset, Targets: in.Targets, Cron: in.Cron, Enabled: in.Enabled,
			}))
		})

	type updateScheduleIn struct {
		ScheduleRef string   `json:"schedule_ref"`
		ProjectID   string   `json:"project_id"`
		Name        string   `json:"name,omitempty"`
		Strategy    string   `json:"strategy,omitempty"`
		Pipeline    string   `json:"pipeline,omitempty"`
		Preset      string   `json:"preset,omitempty"`
		Targets     []string `json:"targets"`
		Cron        string   `json:"cron"`
		Enabled     *bool    `json:"enabled,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "update_schedule", Description: "Replace a schedule definition."},
		func(ctx context.Context, req *mcp.CallToolRequest, in updateScheduleIn) (*mcp.CallToolResult, any, error) {
			ss, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ss.Update(ctx, in.ScheduleRef, service.CreateScheduleRequest{
				ProjectID: in.ProjectID, Name: in.Name, Strategy: in.Strategy, Pipeline: in.Pipeline,
				Preset: in.Preset, Targets: in.Targets, Cron: in.Cron, Enabled: in.Enabled,
			}))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "delete_schedule", Description: "Delete a schedule."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scheduleRefIn) (*mcp.CallToolResult, any, error) {
			ss, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			if err := ss.Delete(ctx, in.ScheduleRef); err != nil {
				return toolOut(nil, err)
			}
			return toolOut(map[string]any{"deleted": true}, nil)
		})

	type scheduleEnabledIn struct {
		ScheduleRef string `json:"schedule_ref"`
		Enabled     bool   `json:"enabled"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "set_schedule_enabled", Description: "Enable or disable a schedule (enabling recomputes the next run)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scheduleEnabledIn) (*mcp.CallToolResult, any, error) {
			ss, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ss.SetEnabled(ctx, in.ScheduleRef, in.Enabled))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "run_schedule", Description: "Fire a schedule immediately (records the run and advances next_run)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scheduleRefIn) (*mcp.CallToolResult, any, error) {
			ss, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ss.RunNow(ctx, in.ScheduleRef))
		})
}
