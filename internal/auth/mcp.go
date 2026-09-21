package auth

import (
	"crypto/subtle"
	"strings"
)

// MCPAuthorized accepts either the static master token (agent/MCP clients) or
// a valid console access JWT — both ride the same Bearer header
// (architecture §11 "同一 Bearer", audit P1-3). With no token configured and
// no account system, the endpoint stays open (as before).
func MCPAuthorized(header, master string, s *Service) bool {
	if master == "" && s == nil {
		return true
	}
	if master != "" && subtle.ConstantTimeCompare([]byte(header), []byte("Bearer "+master)) == 1 {
		return true
	}
	if s != nil && strings.HasPrefix(header, "Bearer ") {
		if _, err := s.VerifyAccess(strings.TrimPrefix(header, "Bearer ")); err == nil {
			return true
		}
	}
	return false
}
