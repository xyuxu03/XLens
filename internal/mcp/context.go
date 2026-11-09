package mcp

import "context"

// Transport names recorded in MCP tool-call audit details.
const (
	TransportHTTP  = "http"
	TransportStdio = "stdio"
)

type transportKey struct{}

// WithTransport annotates a server/request context with its MCP transport.
// HTTPHandlerWithPolicy and ServeStdioWithPolicy install this automatically.
func WithTransport(ctx context.Context, transport string) context.Context {
	return context.WithValue(ctx, transportKey{}, bounded(transport, 32))
}

func transportFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	transport, _ := ctx.Value(transportKey{}).(string)
	return transport
}
