package mcp

import (
	"context"
	"encoding/json"
	"errors"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
)

// registerPipelineTools registers the user-defined pipeline tools (ADR 0010):
// the agent authors, validates and runs the same spec document a human edits
// in the console. No bypass — runs go through ScanService.Create.
func registerPipelineTools(s *mcp.Server, svc *service.Services) {
	needPipelines := func() (*service.PipelineService, error) {
		if svc.Pipelines == nil {
			return nil, errors.New("pipeline store not configured")
		}
		return svc.Pipelines, nil
	}
	rawSpec := func(m map[string]any) (json.RawMessage, error) {
		if m == nil {
			return nil, errors.New("spec is required")
		}
		return json.Marshal(m)
	}

	type noneIn struct{}
	mcp.AddTool(s, &mcp.Tool{Name: "list_converters", Description: "List the registered stage-edge converters (name, from-kind, to-kind). Use these to connect pipeline stages of differing record kinds."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(listOut("converters", service.ListConverters()), nil)
		})

	type listPipelinesIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"include this project's own pipelines (full id or public seq)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_custom_pipelines", Description: "List user-defined pipelines (global plus the given project's), each with its compiled stages and diagnostics."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listPipelinesIn) (*mcp.CallToolResult, any, error) {
			ps, err := needPipelines()
			if err != nil {
				return toolOut(nil, err)
			}
			lst, err := ps.List(ctx, in.ProjectID)
			return toolOut(listOut("pipelines", lst), err)
		})

	type pipelineRefIn struct {
		PipelineRef string `json:"pipeline_ref" jsonschema:"pipeline name, id (pl_<uuid>) or public seq number"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_pipeline", Description: "Get a user-defined pipeline by name/id/seq with its compiled stages and diagnostics."},
		func(ctx context.Context, req *mcp.CallToolRequest, in pipelineRefIn) (*mcp.CallToolResult, any, error) {
			ps, err := needPipelines()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ps.Get(ctx, in.PipelineRef))
		})

	type validatePipelineIn struct {
		Spec map[string]any `json:"spec" jsonschema:"the pipeline spec document (JSON object)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "validate_pipeline", Description: "Dry-compile a pipeline spec (no persistence). Returns the compiled stages plus structured diagnostics with candidate names (capabilities/converters/options) for self-correction."},
		func(ctx context.Context, req *mcp.CallToolRequest, in validatePipelineIn) (*mcp.CallToolResult, any, error) {
			ps, err := needPipelines()
			if err != nil {
				return toolOut(nil, err)
			}
			raw, err := rawSpec(in.Spec)
			if err != nil {
				return toolOut(nil, err)
			}
			res, err := ps.ValidateSpec(raw)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(res, nil)
		})

	type createPipelineIn struct {
		Spec        map[string]any `json:"spec" jsonschema:"the pipeline spec document (JSON object): {schema_version,name,title?,description?,parameters?,stages:[{name,capability,inputs:[{from,convert?,feedback?}],optional?,on_failure?,batch?,feedback?,options?,execution?}]}"`
		Name        string         `json:"name,omitempty" jsonschema:"override spec.name"`
		Title       string         `json:"title,omitempty"`
		Description string         `json:"description,omitempty"`
		Scope       string         `json:"scope,omitempty" jsonschema:"global|project (default global)"`
		ProjectID   string         `json:"project_id,omitempty" jsonschema:"required when scope=project"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "create_pipeline", Description: "Create a user-defined pipeline. The spec is validated at write time; names must not shadow a built-in pipeline or discovery strategy."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createPipelineIn) (*mcp.CallToolResult, any, error) {
			ps, err := needPipelines()
			if err != nil {
				return toolOut(nil, err)
			}
			raw, err := rawSpec(in.Spec)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ps.Create(ctx, service.PipelineRequest{
				Spec: raw, Name: in.Name, Title: in.Title, Description: in.Description,
				Scope: in.Scope, ProjectID: in.ProjectID,
			}))
		})

	type updatePipelineIn struct {
		PipelineRef string         `json:"pipeline_ref" jsonschema:"pipeline name, id or seq"`
		Spec        map[string]any `json:"spec"`
		Name        string         `json:"name,omitempty"`
		Title       string         `json:"title,omitempty"`
		Description string         `json:"description,omitempty"`
		Scope       string         `json:"scope,omitempty"`
		ProjectID   string         `json:"project_id,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "update_pipeline", Description: "Replace a user-defined pipeline definition (bumps its version)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in updatePipelineIn) (*mcp.CallToolResult, any, error) {
			ps, err := needPipelines()
			if err != nil {
				return toolOut(nil, err)
			}
			raw, err := rawSpec(in.Spec)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ps.Update(ctx, in.PipelineRef, service.PipelineRequest{
				Spec: raw, Name: in.Name, Title: in.Title, Description: in.Description,
				Scope: in.Scope, ProjectID: in.ProjectID,
			}))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "delete_pipeline", Description: "Delete a user-defined pipeline."},
		func(ctx context.Context, req *mcp.CallToolRequest, in pipelineRefIn) (*mcp.CallToolResult, any, error) {
			ps, err := needPipelines()
			if err != nil {
				return toolOut(nil, err)
			}
			if err := ps.Delete(ctx, in.PipelineRef); err != nil {
				return toolOut(nil, err)
			}
			return toolOut(map[string]any{"deleted": true}, nil)
		})

	type importPipelineIn struct {
		YAML string `json:"yaml" jsonschema:"the pipeline spec as a YAML document"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "import_pipeline", Description: "Import a pipeline from a YAML spec document."},
		func(ctx context.Context, req *mcp.CallToolRequest, in importPipelineIn) (*mcp.CallToolResult, any, error) {
			ps, err := needPipelines()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ps.ImportYAML(ctx, []byte(in.YAML)))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "export_pipeline", Description: "Export a stored pipeline as a portable YAML document."},
		func(ctx context.Context, req *mcp.CallToolRequest, in pipelineRefIn) (*mcp.CallToolResult, any, error) {
			ps, err := needPipelines()
			if err != nil {
				return toolOut(nil, err)
			}
			b, err := ps.ExportYAML(ctx, in.PipelineRef)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(map[string]any{"yaml": string(b)}, nil)
		})

	type runPipelineIn struct {
		ProjectID string   `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number"`
		Pipeline  string   `json:"pipeline" jsonschema:"pipeline name, id or seq"`
		Targets   []string `json:"targets"`
		Preset    string   `json:"preset,omitempty" jsonschema:"stealth|normal|aggressive|custom"`
		Name      string   `json:"name,omitempty"`
		Confirm   bool     `json:"confirm,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "run_pipeline", Description: "Run a user-defined pipeline against targets (create_scan with a custom pipeline). Returns the scan handle or an over-budget estimate requiring confirm=true."},
		func(ctx context.Context, req *mcp.CallToolRequest, in runPipelineIn) (*mcp.CallToolResult, any, error) {
			return toolOut(svc.Scans.Create(ctx, service.CreateScanRequest{
				ProjectID: in.ProjectID, Name: in.Name, Targets: in.Targets,
				Pipeline: in.Pipeline, Preset: in.Preset, Confirm: in.Confirm,
			}))
		})
}
