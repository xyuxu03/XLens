package auth

import (
	"context"
	"crypto/subtle"
	"strings"

	"github.com/xyuxu/xlens/internal/core/user"
)

// MCPAuthorized accepts either the static master token (agent/MCP clients) or
// a valid console access JWT — both ride the same Bearer header
// (architecture §11 "同一 Bearer", audit P1-3). With no token configured and
// no account system, the endpoint stays open (as before).
//
// Console-issued MCP tokens (user.MCPTokenPrefix) are validated against the
// token store when one is wired.
func MCPAuthorized(header, master string, s *Service, tokens *MCPTokenService) bool {
	return MCPPrincipal(header, master, s, tokens) != nil
}

// MCPPrincipal resolves the principal behind an MCP bearer credential for
// both the authorize decision and audit attribution: "agent" for the static
// master token, "mcp:<name>" for a console-issued token, an admin console
// user for a JWT, or "local" for permissive no-credential mode. Viewer JWTs
// are rejected because MCP exposes write tools and unmasked evidence; viewers
// must use the read-only, masked REST API. Nil means reject.
func MCPPrincipal(header, master string, s *Service, tokens *MCPTokenService) *Principal {
	if master == "" && s == nil && (tokens == nil || !tokens.Available()) {
		return &Principal{Kind: user.RoleAdmin, IsAgent: true, Username: "local"}
	}
	bearer, ok := bearerOf(header)
	if !ok {
		return nil
	}
	if master != "" && subtle.ConstantTimeCompare([]byte(bearer), []byte(master)) == 1 {
		return &Principal{Kind: user.RoleAdmin, IsAgent: true, Username: "agent"}
	}
	if s != nil {
		if p, err := s.VerifyAccess(bearer); err == nil {
			if p.Kind == user.RoleViewer {
				return nil
			}
			return p
		}
	}
	if tokens.Available() && looksLikeConsoleMCPToken(bearer) {
		if token, ok := tokens.AuthorizeToken(context.Background(), bearer); ok {
			return &Principal{
				Kind: user.RoleAdmin, IsAgent: true, Username: "mcp:" + token.Name,
				MCPTokenID: token.ID, AllowedTools: token.AllowedTools,
			}
		}
	}
	return nil
}

// bearerOf extracts the credential from an "Authorization: Bearer <token>"
// header value.
func bearerOf(header string) (string, bool) {
	if !strings.HasPrefix(header, "Bearer ") {
		return "", false
	}
	token := strings.TrimPrefix(header, "Bearer ")
	if token == "" {
		return "", false
	}
	return token, true
}
