package scan

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/scanner/model"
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

// EvAuthInvalid is the scan event type fired by the auth preflight when the
// configured auth material looks rejected (批次 A4). Expired cookies are the
// most common silent failure of authenticated scans: every result quietly
// disappears behind 401s while the scan "completes" green.
const EvAuthInvalid = "auth_invalid"

// preflightAuth performs one authenticated GET against the first domain-ish
// target of the scan and reports an auth_invalid event when the response is
// a clear rejection (401/403). Best-effort: fire-and-forget, network errors
// are ignored (the probe target may legitimately not serve HTTP).
func preflightAuth(ctx context.Context, store model.EventStore, scanID string, target string, auth policy.AuthOptions, log interface {
	Warn(msg string, args ...any)
}) {
	hdrs := map[string]string(auth.Headers)
	if hdrs == nil {
		hdrs = map[string]string{}
	}
	if auth.Cookies != "" {
		hdrs["Cookie"] = auth.Cookies
	}
	rules, ok := netx.RulesFromContext(ctx)
	if !ok {
		rules = netx.PublicOnlyRules()
	}
	client, err := netx.GuardedClient(&http.Client{Timeout: 8 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse // do not follow: the first verdict is what matters
	}}, rules.ProxyURL, rules)
	if err != nil {
		log.Warn("auth preflight: build guarded client failed", "err", err)
		return
	}
	// A URL target (https://host/path) is used as-is; a bare host/domain is
	// probed under https then http. The old code always prepended scheme://,
	// which double-schemed URL targets into https://https://example.com/.
	var probeURLs []string
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		probeURLs = []string{strings.TrimSuffix(target, "/") + "/"}
	} else {
		probeURLs = []string{"https://" + target + "/", "http://" + target + "/"}
	}
	for _, raw := range probeURLs {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			continue
		}
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			continue // not serving this scheme — try the other
		}
		_ = resp.Body.Close()
		scheme := "https"
		if strings.HasPrefix(raw, "http://") {
			scheme = "http"
		}
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			ev := &model.ScanEvent{
				ScanID:    scanID,
				Type:      EvAuthInvalid,
				Payload:   map[string]any{"target": target, "status": resp.StatusCode, "scheme": scheme},
				CreatedAt: time.Now().UTC(),
			}
			if _, aerr := store.AppendEvent(context.WithoutCancel(ctx), ev); aerr != nil {
				log.Warn("auth preflight: append event failed", "err", aerr)
			}
			log.Warn("auth preflight: configured auth material looks rejected — check for expired cookies/headers",
				"scan", scanID, "target", target, "status", fmt.Sprintf("%d %s", resp.StatusCode, scheme))
		}
		return // first responding scheme decides
	}
}
