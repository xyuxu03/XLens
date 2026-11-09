package exec

import (
	"strings"

	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// GuardProxyURL exposes the same scope/egress proxy used by normal executors
// to single-target operator tools such as screenshots. Callers must release.
func GuardProxyURL(enforcement *policy.Enforcement, upstream string) (string, func(), error) {
	return guardProxyURL(guardOf(enforcement), upstream)
}

// HeadersFromAuth renders project authentication without duplicating header
// and cookie folding in operator-facing services.
func HeadersFromAuth(auth policy.AuthOptions) map[string]string {
	if auth.Empty() {
		return nil
	}
	out := make(map[string]string, len(auth.Headers)+1)
	for key, value := range auth.Headers {
		if key = strings.TrimSpace(key); key != "" && strings.TrimSpace(value) != "" {
			out[key] = strings.TrimSpace(value)
		}
	}
	if cookies := strings.TrimSpace(auth.Cookies); cookies != "" {
		out["Cookie"] = cookies
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
