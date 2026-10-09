package mcp

import (
	"context"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
)

// registerMetaTools registers the three meta-info tools: what strategies and
// pipelines exist, and whether the platform is actually ready to use them.
func registerMetaTools(s *mcp.Server, svc *service.Services) {
	type noneIn struct{}
	mcp.AddTool(s, &mcp.Tool{Name: "list_strategies", Description: "List the discovery strategies (subdomain|web|network|full|tls|vuln) with stage chains and default budgets — the input vocabulary for discover_assets."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(listOut("strategies", service.ListStrategies()), nil)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "list_capabilities", Description: "Platform readiness flags + capability registry. Check vuln_configured (false = nuclei has no templates — set adapters.nuclei.template_dirs or drop them into <data>/nuclei-templates/, else vuln strategy yields nothing) and subfinder_providers_configured (false = weak subdomain coverage) BEFORE running discovery; report missing prerequisites to the operator instead of burning a scan."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(map[string]any{
				"capabilities":                   service.ListCapabilities(),
				"proxy_configured":               svc.ProxyConfigured(),
				"subfinder_providers_configured": svc.SubfinderConfigured,
				"vuln_configured":                svc.VulnConfigured,
			}, nil)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "list_pipelines", Description: "List pipelines usable by create_scan: builtin templates (stages shown) + custom pipelines defined in the console (names only)."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			out := map[string]any{"pipelines": service.ListPipelines()}
			// Merge custom pipelines so the agent can address them by name in
			// create_scan (custom pipeline CRUD lives on REST/console).
			if svc.Pipelines != nil {
				if custom, err := svc.Pipelines.List(ctx, ""); err == nil && len(custom) > 0 {
					out["custom_pipelines"] = custom
				}
			}
			return toolOut(out, nil)
		})
}
