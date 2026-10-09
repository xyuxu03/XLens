package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
)

// registerProjectTools registers the project lifecycle tools. Projects are
// the scope/egress container; agents create one per engagement.
func registerProjectTools(s *mcp.Server, svc *service.Services) {
	type createProjectIn struct {
		Name         string         `json:"name" jsonschema:"project name"`
		ScopeDomains []string       `json:"scope_domains,omitempty"`
		ScopeCIDRs   []string       `json:"scope_cidrs,omitempty"`
		EgressPolicy map[string]any `json:"egress_policy,omitempty" jsonschema:"egress policy: {deny_private: bool, deny_metadata: bool, proxy_id: '' (platform default) | 'direct' | a proxy pool entry id, allow_cidrs: [...], deny_cidrs: [...]} — see list_proxies for pool entries"`
		Auth         map[string]any `json:"auth,omitempty" jsonschema:"optional HTTP auth for behind-login assets: {headers: {Authorization: 'Bearer …'}, cookies: 'session=…; token=…'} — applied to http_probe/crawl/vuln_scan"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "create_project", Description: "Create a project (scope + egress + optional auth). Do this first: every scan and query is scoped to a project. Pass auth.headers/auth.cookies to reach session-protected assets."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createProjectIn) (*mcp.CallToolResult, any, error) {
			p, err := svc.Projects.Create(ctx, service.CreateProjectRequest{
				Name: in.Name, ScopeDomains: in.ScopeDomains, ScopeCIDRs: in.ScopeCIDRs, EgressPolicy: in.EgressPolicy, Auth: in.Auth,
			})
			return toolOut(p, err)
		})

	type listProjectsIn struct{}
	mcp.AddTool(s, &mcp.Tool{Name: "list_projects", Description: "List all projects."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ listProjectsIn) (*mcp.CallToolResult, any, error) {
			ps, err := svc.Projects.List(ctx)
			return toolOut(listOut("projects", ps), err)
		})

	type projectIDIn struct {
		ProjectID string `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "delete_project", Description: "Delete a project and everything it owns (assets, endpoints, scans). Rejected while it has active scans — cancel them first."},
		func(ctx context.Context, req *mcp.CallToolRequest, in projectIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("deleted"), svc.Projects.Delete(ctx, in.ProjectID))
		})
}

// registerScanTools registers the scan-run tools. Every scan-producing tool
// funnels through ScanService.Create — the same planner→scheduler path as
// REST, no bypass (architecture §5.4 / §11).
//
// The two entry points are deliberately few and semantic:
//   - discover_assets: the one-button recon (targets + strategy); prefer this.
//   - create_scan: explicit pipeline (builtin or custom name) for power users.
func registerScanTools(s *mcp.Server, svc *service.Services) {
	scans := svc.Scans

	type discoverAssetsIn struct {
		ProjectID string                   `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Targets   []string                 `json:"targets" jsonschema:"raw targets (domains, subdomains, IPs, CIDRs, ranges, URLs)"`
		Strategy  string                   `json:"strategy" jsonschema:"subdomain|web|network|full|tls|vuln"`
		Name      string                   `json:"name,omitempty"`
		Confirm   bool                     `json:"confirm,omitempty" jsonschema:"set true to confirm an over-budget expansion estimate"`
		Preset    string                   `json:"preset,omitempty" jsonschema:"stealth|normal|aggressive|custom"`
		Params    *service.DiscoveryParams `json:"params,omitempty" jsonschema:"advanced: max_rounds, max_jobs_per_stage, tags (vuln: nuclei tags, default curated unauth/exposure), severities, no_brute, dast"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "discover_assets", Description: "ONE-BUTTON RECON — prefer this over create_scan. Give targets + a strategy (subdomain|web|network|full|tls|vuln); XLens expands the asset graph itself (event-driven, scope-guarded, budget-bounded). vuln runs curated nuclei tags on live web assets. Returns the run handle (then poll get_scan), or an estimate requiring confirm=true."},
		func(ctx context.Context, req *mcp.CallToolRequest, in discoverAssetsIn) (*mcp.CallToolResult, any, error) {
			r := service.CreateScanRequest{
				ProjectID: in.ProjectID, Name: in.Name, Targets: in.Targets,
				Strategy: in.Strategy, Preset: in.Preset, Confirm: in.Confirm,
			}
			if in.Params != nil {
				b, err := json.Marshal(in.Params)
				if err != nil {
					return nil, nil, err
				}
				r.Params = b
			}
			return toolOut(scans.Create(ctx, r))
		})

	type createScanIn struct {
		ProjectID string          `json:"project_id" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Targets   []string        `json:"targets" jsonschema:"raw targets (domains, subdomains, IPs, CIDRs, ranges, ASN, URLs)"`
		Pipeline  string          `json:"pipeline,omitempty" jsonschema:"builtin pipeline (dns|port_scan|http_probe|tls_inspect|crawl|vulnerability_scan|fuzz|service_scan|…) or a custom pipeline name"`
		Preset    string          `json:"preset,omitempty" jsonschema:"stealth|normal|aggressive|custom"`
		Name      string          `json:"name,omitempty"`
		Confirm   bool            `json:"confirm,omitempty" jsonschema:"set true to confirm an over-budget expansion estimate"`
		Override  json.RawMessage `json:"override,omitempty" jsonschema:"strict policy override; unknown fields are rejected"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "create_scan", Description: "Create a scan from raw targets and an explicit pipeline (builtin or custom). Use only when discover_assets' strategies don't fit (single capability, custom chain). Returns the scan handle, or an estimate requiring confirm=true."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createScanIn) (*mcp.CallToolResult, any, error) {
			return toolOut(scans.Create(ctx, service.CreateScanRequest{
				ProjectID: in.ProjectID, Name: in.Name, Targets: in.Targets,
				Pipeline: in.Pipeline, Preset: in.Preset, Override: in.Override, Confirm: in.Confirm,
			}))
		})

	type scanIDIn struct {
		ScanID string `json:"scan_id" jsonschema:"full id (scan_<uuid>) or its public seq number (e.g. \"1\")"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_scan", Description: "Get one scan/discovery run: status, per-stage progress, error. Poll this until terminal, then query the results (search_assets scan_id=… / list_findings / get_target_card). NOTE: progress.findings = count of ASSET records ingested by that run (subdomains/ips/urls/…), NOT vulnerabilities — vulnerability findings live in asset_counts.vulnerability and list_findings."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scanIDIn) (*mcp.CallToolResult, any, error) {
			sc, err := scans.Get(ctx, in.ScanID)
			if err != nil {
				return toolOut(nil, err)
			}
			// Attach the per-type asset counts so one call tells the agent both
			// the state AND the yield (replaces the old get_discovery tool).
			out := map[string]any{"scan": sc}
			if sum, serr := scans.Summary(ctx, in.ScanID); serr == nil && sum != nil {
				out["asset_counts"] = sum.AssetCounts
			}
			return toolOut(out, nil)
		})

	type listScansIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"full id (proj_<uuid>) or its public seq number (e.g. \"1\")"`
		Status    string `json:"status,omitempty" jsonschema:"pending|running|pausing|paused|cancelling|completed|failed|cancelled"`
		Limit     int    `json:"limit,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_scans", Description: "List scans/discovery runs, newest first."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listScansIn) (*mcp.CallToolResult, any, error) {
			pid, err := svc.Projects.ResolveID(ctx, in.ProjectID)
			if err != nil {
				return toolOut(nil, err)
			}
			q := model.ScanQuery{ProjectID: pid, Limit: in.Limit}
			if in.Status != "" && model.ScanStatus(in.Status).Valid() {
				q.Statuses = []model.ScanStatus{model.ScanStatus(in.Status)}
			}
			lst, err := scans.List(ctx, q)
			return toolOut(listOut("scans", lst), err)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "cancel_scan", Description: "Cancel a running scan (interrupt in-flight jobs, cancel queued). To redo a failed scan, simply create a new one."},
		func(ctx context.Context, req *mcp.CallToolRequest, in scanIDIn) (*mcp.CallToolResult, any, error) {
			return toolOut(statusOK("cancelled"), scans.Cancel(ctx, in.ScanID))
		})
}

// ---------------------------------------------------------------------------
// shared helpers (used across the mcp package)
// ---------------------------------------------------------------------------

func statusOK(status string) map[string]string { return map[string]string{"status": status} }

// toolOut adapts (value, error) to the typed tool result contract: errors
// become tool errors (visible to the agent), values become structured
// content. ErrConfirmationRequired is NOT an error — it carries the estimate
// the agent needs to decide.
func toolOut(v any, err error) (*mcp.CallToolResult, any, error) {
	if err != nil && !errors.Is(err, service.ErrConfirmationRequired) {
		return nil, nil, err
	}
	return nil, v, nil
}

// listOut wraps a list result in an object so the tool's structuredContent is
// always a record (the MCP spec requires an object; strict clients such as
// opencode reject a bare JSON array). Empty lists are emitted as [] rather
// than null.
func listOut(key string, v any) any {
	rv := reflect.ValueOf(v)
	if v == nil || (rv.Kind() == reflect.Slice && rv.IsNil()) {
		return map[string]any{key: []any{}}
	}
	return map[string]any{key: v}
}
