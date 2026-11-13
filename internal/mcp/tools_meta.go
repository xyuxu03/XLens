package mcp

import (
	"context"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/rules"
)

// registerMetaTools registers the three meta-info tools: what strategies and
// pipelines exist, and whether the platform is actually ready to use them.
func registerMetaTools(s *mcp.Server, svc *service.Services) {
	type noneIn struct{}
	mcp.AddTool(s, catalogTool("list_strategies"),
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(listOut("strategies", rules.ListStrategies()), nil)
		})

	mcp.AddTool(s, catalogTool("list_capabilities"),
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(map[string]any{
				"capabilities":                   rules.ListCapabilities(),
				"proxy_configured":               svc.ProxyConfigured(),
				"subfinder_providers_configured": svc.SubfinderConfigured,
				"vuln_configured":                svc.VulnConfigured,
			}, nil)
		})

	mcp.AddTool(s, catalogTool("list_pipelines"),
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			out := map[string]any{"pipelines": rules.ListPipelines()}
			// Merge custom pipelines so the agent can address them by name in
			// create_scan (custom pipeline CRUD lives on REST/console).
			if svc.Pipelines != nil {
				if custom, err := svc.Pipelines.List(ctx, ""); err == nil && len(custom) > 0 {
					out["custom_pipelines"] = custom
				}
			}
			return toolOut(out, nil)
		})

	// Proxy pool (console-managed): agents read the pool to pick a
	// egress_policy.proxy_id for projects (writes stay on the console REST
	// surface).
	mcp.AddTool(s, catalogTool("list_proxies"),
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			if svc.Proxies == nil {
				return toolOut(map[string]any{"proxies": []any{}, "default": map[string]any{}}, nil)
			}
			out := map[string]any{}
			ps, err := svc.Proxies.List(ctx)
			if err != nil {
				return toolOut(nil, err)
			}
			out["proxies"] = ps
			if d, derr := svc.Proxies.Default(ctx); derr == nil && d != nil {
				out["default"] = d
			}
			return toolOut(out, nil)
		})
}
