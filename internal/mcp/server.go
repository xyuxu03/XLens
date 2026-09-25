// Package mcp exposes the XLens service layer over the Model Context
// Protocol (M5, architecture §11): the full tool set — projects, scan
// lifecycle, convenience scan_*, single-capability runs, queries, profiles,
// meta info and OOB sessions — on stdio and streamable-HTTP transports. MCP
// is a thin service wrapper with exactly the same rights as REST; every scan
// goes through the same planner→scheduler→queue→worker path, no bypass.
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

// NewServer builds an MCP server with the full XLens tool set.
func NewServer(svc *service.Services, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: ServerName, Version: version}, nil)
	registerScanTools(s, svc)
	registerDiscoveryTools(s, svc)
	registerPipelineTools(s, svc)
	registerScheduleTools(s, svc)
	registerNotifyTools(s, svc)
	registerQueryTools(s, svc)
	registerMetaTools(s, svc)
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
