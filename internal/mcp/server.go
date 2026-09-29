// Package mcp exposes the XLens service layer over the Model Context
// Protocol. The tool set is intentionally small and semantic (18 tools): a
// recon agent should not have to choose among 80+ overlapping wrappers.
//
// Design (架构重心转移: 扫描编排 → 情报消费):
//   - 3 domains: projects → scan runs → intel queries.
//   - discover_assets is the one-button entry (strategies, not pipelines);
//     create_scan covers custom-pipeline power users.
//   - The intel layer (target_card / list_findings / high_value_targets /
//     search_endpoints) is first-class: agents query the aggregated attack
//     surface, they don't page raw asset lists.
//   - Platform management (schedules, notification channels, pipeline CRUD)
//     stays on REST/console — agents don't need it mid-engagement.
//
// MCP is a thin service wrapper with exactly the same rights as REST; every
// scan goes through the same planner→scheduler→queue→worker path, no bypass.
package mcp

import (
	"context"
	"net/http"
	"os"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
)

// ServerInfo is the server implementation identity.
const ServerName = "xlens"

// NewServer builds an MCP server with the focused XLens tool set (18 tools).
func NewServer(svc *service.Services, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: ServerName, Version: version}, nil)
	registerProjectTools(s, svc)
	registerScanTools(s, svc)
	registerQueryTools(s, svc)
	registerIntelTools(s, svc)
	registerMetaTools(s, svc)
	registerOOBTools(s, svc)
	return s
}

// HTTPHandler returns the streamable-HTTP MCP handler. It is mounted on the
// main HTTP server at /mcp behind the same Bearer authentication as REST
// (architecture §11 / §15.5).
func HTTPHandler(svc *service.Services, version string) http.Handler {
	server := NewServer(svc, version)
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
}

// ServeStdio runs the MCP server over stdio (local usage, no authentication
// per architecture §15.5) until stdin closes.
func ServeStdio(ctx context.Context, svc *service.Services, version string) error {
	s := NewServer(svc, version)
	return s.Run(ctx, &mcp.StdioTransport{})
}

var _ = os.Stdout // keep os import for future stdio options
