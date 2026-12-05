// Package mcp exposes the XLens service layer over the Model Context
// Protocol. /mcp/core is the six-tool recon task surface; /mcp and stdio
// retain the lower-level power-user tools without overlapping wrappers.
//
// Design (架构重心转移: 扫描编排 → 情报消费):
//   - recon_start/wait/status/results + asset_profile/recon_stop are the
//     default agent workflow; projects, strategies and policies stay internal.
//   - discover_assets/create_scan remain for explicit strategy/pipeline use
//     (built-in templates only — custom pipelines were removed).
//   - The intel layer (target_card / list_findings / high_value_targets /
//     search_endpoints) is first-class: agents query the aggregated attack
//     surface, they don't page raw asset lists.
//   - Platform management (schedules, notification channels) stays on
//     REST/console — agents don't need it mid-engagement.
//
// MCP is a thin service wrapper with exactly the same rights as REST; every
// scan goes through the same planner→scheduler→queue→worker path, no bypass.
package mcp

import (
	"context"
	"net/http"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
)

// ServerName is the server implementation identity.
const ServerName = "xlens"

// NewServerWithPolicy builds an MCP server using policy. Pass the same Policy
// to management routes so runtime, process-local updates are shared; persistent
// settings are visible across policy instances as well.
func NewServerWithPolicy(svc *service.Services, version string, policy *Policy) *mcp.Server {
	if policy == nil {
		policy = NewPolicy(svc)
	}
	s := mcp.NewServer(&mcp.Implementation{Name: ServerName, Version: version}, nil)
	registerReconTools(s, svc)
	registerProjectTools(s, svc)
	registerScanTools(s, svc)
	registerQueryTools(s, svc)
	registerIntelTools(s, svc)
	registerMetaTools(s, svc)
	s.AddReceivingMiddleware(policy.Middleware())
	return s
}

// NewCoreServerWithPolicy builds the intentionally tiny recon-task MCP server:
// only the six recon task tools. It is mounted at /mcp/core; /mcp keeps the
// full power-user surface.
func NewCoreServerWithPolicy(svc *service.Services, version string, policy *Policy) *mcp.Server {
	if policy == nil {
		policy = NewPolicy(svc)
	}
	s := mcp.NewServer(&mcp.Implementation{Name: ServerName + "-core", Version: version}, nil)
	registerReconTools(s, svc)
	s.AddReceivingMiddleware(policy.Middleware())
	return s
}

// HTTPHandlerWithPolicy is HTTPHandler with explicit shared policy injection.
// The outer authentication gate must also attach auth.WithMCPPrincipal and
// audit.WithActor to the request context.
func HTTPHandlerWithPolicy(svc *service.Services, version string, policy *Policy) http.Handler {
	if policy == nil {
		policy = NewPolicy(svc)
	}
	server := NewServerWithPolicy(svc, version, policy)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(WithTransport(r.Context(), TransportHTTP))
		handler.ServeHTTP(w, r)
	})
}

// CoreHTTPHandlerWithPolicy returns the six-tool recon-task handler. Advanced
// project/pipeline/query tools stay on HTTPHandlerWithPolicy (/mcp).
func CoreHTTPHandlerWithPolicy(svc *service.Services, version string, policy *Policy) http.Handler {
	if policy == nil {
		policy = NewPolicy(svc)
	}
	server := NewCoreServerWithPolicy(svc, version, policy)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(WithTransport(r.Context(), TransportHTTP))
		handler.ServeHTTP(w, r)
	})
}

// ServeStdioWithPolicy is ServeStdio with explicit shared policy injection.
func ServeStdioWithPolicy(ctx context.Context, svc *service.Services, version string, policy *Policy) error {
	s := NewServerWithPolicy(svc, version, policy)
	return s.Run(WithTransport(ctx, TransportStdio), &mcp.StdioTransport{})
}
