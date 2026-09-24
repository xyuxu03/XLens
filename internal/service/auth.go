package service

import (
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// authFromProject reads the project's HTTP auth material from config.auth:
//
//	{ "headers": {"Authorization": "Bearer ...", "X-API-Key": "..."},
//	  "cookies": "session=abc; token=xyz" }
//
// The material is stamped into every scan the project runs and applied by the
// web-facing capabilities (http_probe / crawl / vuln_scan), so session-
// protected assets become reachable. A per-scan `override.auth` (ADR 0007)
// takes precedence when set.
func authFromProject(proj *asset.Project) policy.AuthOptions {
	if proj == nil || proj.Config == nil {
		return policy.AuthOptions{}
	}
	raw, ok := proj.Config["auth"].(map[string]any)
	if !ok {
		return policy.AuthOptions{}
	}
	out := policy.AuthOptions{Cookies: strOf(raw["cookies"])}
	if m, ok := raw["headers"].(map[string]any); ok {
		out.Headers = map[string]string{}
		for k, v := range m {
			if s, ok := v.(string); ok && strings.TrimSpace(k) != "" && s != "" {
				out.Headers[k] = s
			}
		}
		if len(out.Headers) == 0 {
			out.Headers = nil
		}
	}
	return out
}

func strOf(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}
