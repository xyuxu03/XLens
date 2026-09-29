package mcp

import (
	"context"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
)

// registerIntelTools registers the recon-intelligence tools: the aggregated,
// ranked, next-action-annotated attack surface. These are the tools that turn
// XLens from "a scanner wrapper" into "the attack-surface intelligence layer"
// (架构重心转移).
func registerIntelTools(s *mcp.Server, svc *service.Services) {
	intel := svc.Intel
	resolveProject := func(ctx context.Context, id string) (string, error) {
		return svc.Projects.ResolveID(ctx, id)
	}

	// THE headline tool: one call → the full attack surface of one webapp.
	type targetCardIn struct {
		ProjectID string `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Target    string `json:"target" jsonschema:"host, domain or URL of the webapp to profile (e.g. \"app.example.com\" or \"https://app.example.com\")"`
		Limit     int    `json:"limit,omitempty" jsonschema:"max endpoints/findings to return (default 100)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_target_card", Description: "ONE-SHOT ATTACK SURFACE of a webapp: technologies, endpoints (with auth_required flags), severity-ranked findings (with PoC curls), leaked secrets, TLS certificate, a 0-100 exploitability score and curated next actions. Call this right after a discovery run for every interesting host — it replaces paging search_assets/search_endpoints/list_findings separately."},
		func(ctx context.Context, req *mcp.CallToolRequest, in targetCardIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			card, err := intel.TargetCard(ctx, pid, in.Target, in.Limit)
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
	mcp.AddTool(s, &mcp.Tool{Name: "list_findings", Description: "Vulnerability findings, severity-ranked and deduplicated, each with its PoC curl and a curated next_action hint (what to try: replay, OOB-confirm, mine for creds…). Filter by severity/tag/host. This is the first place to look after a vuln run."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listFindingsIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			fs, err := intel.ListFindings(ctx, service.FindingsQuery{
				ProjectID: pid, Severity: in.Severity, Tag: in.Tag, Host: in.Host, Limit: in.Limit,
			})
			return toolOut(listOut("findings", fs), err)
		})

	// The prioritization tool: which targets to hit first.
	type highValueIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Limit     int    `json:"limit,omitempty" jsonschema:"max targets (default 20)"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_high_value_targets", Description: "Webapps ranked by exploitability signals (findings, leaked secrets, auth surface, breadth). Use after a discovery run to pick where to spend manual effort first; then drill into each with get_target_card."},
		func(ctx context.Context, req *mcp.CallToolRequest, in highValueIn) (*mcp.CallToolResult, any, error) {
			pid, err := resolveProject(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			ts, err := intel.HighValueTargets(ctx, pid, in.Limit)
			return toolOut(listOut("targets", ts), err)
		})
}
