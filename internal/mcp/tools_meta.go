package mcp

import (
	"context"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/rules"
)

// registerMetaTools registers the three meta-info tools: what strategies and
// pipelines exist, and whether the platform is actually ready to use them.
//
// Pipeline listing covers the built-in template catalog only: fixed recipes
// are the sole execution path and custom pipelines no longer exist.
func registerMetaTools(s *mcp.Server, svc *service.Services) {
	type noneIn struct{}
	mcp.AddTool(s, catalogTool("list_strategies"),
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(listOut("strategies", rules.ListStrategies()), nil)
		})

	mcp.AddTool(s, catalogTool("list_capabilities"),
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			vulnConfigured, _ := svc.VulnRuntime()
			return toolOut(map[string]any{
				"capabilities":     rules.ListCapabilities(),
				"proxy_configured": svc.ProxyConfigured(),
				"vuln_configured":  vulnConfigured,
			}, nil)
		})

	mcp.AddTool(s, catalogTool("list_pipelines"),
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(map[string]any{"pipelines": rules.ListPipelines()}, nil)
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
