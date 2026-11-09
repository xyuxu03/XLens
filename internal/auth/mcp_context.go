package auth

import "context"

type mcpPrincipalKey struct{}

// WithMCPPrincipal attaches only the authenticated role/identity metadata to
// an MCP request context. The bearer credential itself is never retained.
// The /mcp HTTP gate should call this immediately after MCPPrincipal succeeds
// so tool middleware can enforce viewer read-only access.
func WithMCPPrincipal(ctx context.Context, principal *Principal) context.Context {
	if principal == nil {
		return ctx
	}
	copy := *principal
	return context.WithValue(ctx, mcpPrincipalKey{}, &copy)
}

// MCPPrincipalFromContext returns role/identity metadata installed by the MCP
// authentication gate. Stdio and older embedders may intentionally have none;
// their historical local-admin behaviour remains unchanged.
func MCPPrincipalFromContext(ctx context.Context) (*Principal, bool) {
	if ctx == nil {
		return nil, false
	}
	principal, ok := ctx.Value(mcpPrincipalKey{}).(*Principal)
	if !ok || principal == nil {
		return nil, false
	}
	copy := *principal
	return &copy, true
}
