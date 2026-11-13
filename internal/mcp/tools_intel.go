package mcp

import (
	"context"
	"errors"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/intel"
)

// registerIntelTools registers the recon-intelligence tools: the aggregated,
// ranked, next-action-annotated attack surface. These are the tools that turn
// XLens from "a scanner wrapper" into "the attack-surface intelligence layer"
// (架构重心转移).
func registerIntelTools(s *mcp.Server, svc *service.Services) {
	svcIntel := svc.Intel
	resolveProject := func(ctx context.Context, id string) (string, error) {
		return svc.Projects.ResolveID(ctx, id)
	}

	// THE headline tool: one call → the full attack surface of one webapp.
	type targetCardIn struct {
		ProjectID string `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Target    string `json:"target" jsonschema:"host, domain or URL of the webapp to profile (e.g. \"app.example.com\" or \"https://app.example.com\")"`
		Limit     int    `json:"limit,omitempty" jsonschema:"max endpoints/findings to return (default 100)"`
	}
	mcp.AddTool(s, catalogTool("get_target_card"),
		func(ctx context.Context, req *mcp.CallToolRequest, in targetCardIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			card, err := svcIntel.TargetCard(ctx, pid, in.Target, in.Limit)
			if err == nil && card != nil {
				card.Secrets = maskMCPAssets(ctx, card.Secrets)
			}
			return toolOut(card, err)
		})

	// The vuln triage tool: severity-ranked, deduplicated, next-action hints.
	type listFindingsIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Severity  string `json:"severity,omitempty" jsonschema:"critical|high|medium|low|info"`
		Tag       string `json:"tag,omitempty" jsonschema:"nuclei tag filter (e.g. unauth, rce, exposure)"`
		Host      string `json:"host,omitempty" jsonschema:"substring filter on the matched target"`
		Limit     int    `json:"limit,omitempty" jsonschema:"max findings (default 200)"`
	}
	mcp.AddTool(s, catalogTool("list_findings"),
		func(ctx context.Context, req *mcp.CallToolRequest, in listFindingsIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			fs, err := svcIntel.ListFindings(ctx, intel.FindingsQuery{
				ProjectID: pid, Severity: in.Severity, Tag: in.Tag, Host: in.Host, Limit: in.Limit,
			})
			return toolOut(listOut("findings", fs), err)
		})

	// The prioritization tool: which targets to hit first.
	type highValueIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Limit     int    `json:"limit,omitempty" jsonschema:"max targets (default 20)"`
	}
	mcp.AddTool(s, catalogTool("list_high_value_targets"),
		func(ctx context.Context, req *mcp.CallToolRequest, in highValueIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			ts, err := svcIntel.HighValueTargets(ctx, pid, in.Limit)
			return toolOut(listOut("targets", ts), err)
		})

	type lookupICPIn struct {
		Domain string `json:"domain" jsonschema:"domain or URL to look up in the MIIT ICP registry (e.g. example.com)"`
	}
	mcp.AddTool(s, catalogTool("lookup_icp"),
		func(ctx context.Context, req *mcp.CallToolRequest, in lookupICPIn) (*mcp.CallToolResult, any, error) {
			if svc.ICPLookup == nil {
				return toolOut(nil, errICPLookupDisabled)
			}
			res, err := svc.ICPLookup.Query(ctx, in.Domain)
			return toolOut(res, err)
		})

	type searchLeakIn struct {
		Query string `json:"query" jsonschema:"domain, company or keyword to search in public GitHub code"`
		Limit int    `json:"limit,omitempty" jsonschema:"max results (default 30, max 100)"`
	}
	mcp.AddTool(s, catalogTool("search_github_leaks"),
		func(ctx context.Context, req *mcp.CallToolRequest, in searchLeakIn) (*mcp.CallToolResult, any, error) {
			if svc.GitHub == nil {
				return toolOut(nil, errors.New("GitHub search is not configured"))
			}
			res, err := svc.GitHub.Search(ctx, in.Query, in.Limit)
			return toolOut(res, err)
		})

	type searchCVEIn struct {
		Query string `json:"query" jsonschema:"CVE id, product or keyword"`
		Limit int    `json:"limit,omitempty" jsonschema:"max results (default 30, max 100)"`
	}
	mcp.AddTool(s, catalogTool("search_cve"),
		func(ctx context.Context, req *mcp.CallToolRequest, in searchCVEIn) (*mcp.CallToolResult, any, error) {
			if svc.CVE == nil {
				return toolOut(nil, errors.New("CVE search is not configured"))
			}
			res, err := svc.CVE.Search(ctx, in.Query, in.Limit)
			return toolOut(res, err)
		})

	mcp.AddTool(s, catalogTool("list_intel_monitors"),
		func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			if svc.IntelMonitors == nil {
				return toolOut(nil, errors.New("intel monitors are not configured"))
			}
			items, err := svc.IntelMonitors.List(ctx)
			return toolOut(listOut("monitors", items), err)
		})

	type runMonitorIn struct {
		ID string `json:"id" jsonschema:"monitor id (im_...) or public seq"`
	}
	mcp.AddTool(s, catalogTool("run_intel_monitor"),
		func(ctx context.Context, req *mcp.CallToolRequest, in runMonitorIn) (*mcp.CallToolResult, any, error) {
			if svc.IntelMonitors == nil {
				return toolOut(nil, errors.New("intel monitors are not configured"))
			}
			run, err := svc.IntelMonitors.RunNow(ctx, in.ID)
			return toolOut(run, err)
		})

	type monitorResultsIn struct {
		ID string `json:"id" jsonschema:"monitor id (im_...) or public seq"`
	}
	mcp.AddTool(s, catalogTool("intel_monitor_results"),
		func(ctx context.Context, req *mcp.CallToolRequest, in monitorResultsIn) (*mcp.CallToolResult, any, error) {
			if svc.IntelMonitors == nil {
				return toolOut(nil, errors.New("intel monitors are not configured"))
			}
			view, err := svc.IntelMonitors.Results(ctx, in.ID)
			return toolOut(view, err)
		})
}

var errICPLookupDisabled = errors.New("ICP lookup is disabled")
