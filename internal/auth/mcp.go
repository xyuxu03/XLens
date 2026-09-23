package auth

import (
	"context"
	"crypto/subtle"
	"strings"
)

// MCPAuthorized accepts either the static master token (agent/MCP clients) or
// a valid console access JWT — both ride the same Bearer header
// (architecture §11 "同一 Bearer", audit P1-3). With no token configured and
// no account system, the endpoint stays open (as before).
//
// Console-issued MCP tokens (user.MCPTokenPrefix) are validated against the
// token store when one is wired.
func MCPAuthorized(header, master string, s *Service, tokens *MCPTokenService) bool {
	if master == "" && s == nil && (tokens == nil || !tokens.Available()) {
		return true
	}
	bearer, ok := bearerOf(header)
	if !ok {
		return false
	}
	if master != "" && subtle.ConstantTimeCompare([]byte(bearer), []byte(master)) == 1 {
		return true
	}
	if s != nil {
		if _, err := s.VerifyAccess(bearer); err == nil {
			return true
		}
	}
	if tokens.Available() && looksLikeConsoleMCPToken(bearer) {
		if _, ok := tokens.Authorize(context.Background(), bearer); ok {
			return true
		}
	}
	return false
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
