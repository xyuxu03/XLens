package contract

import (
	"context"
	"net/netip"
	"strconv"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/merger"
)

// Page is the pagination envelope for agent-facing list results (M5.1):
// items + total + navigation fields so agents can page without flooding
// their context window.
type Page[T any] struct {
	Items   []T  `json:"items"`
	Total   int  `json:"total"`
	Offset  int  `json:"offset"`
	Limit   int  `json:"limit"`
	HasMore bool `json:"has_more"`
}

// ResolveProjectRef accepts the full proj_<uuid> id or a plain integer seq
// (the public ID shown in the UI) and resolves the project. Unknown shapes
// fall through to the id lookup so ErrNotFound propagates.
func ResolveProjectRef(ctx context.Context, projects asset.ProjectStore, idOrSeq string) (*asset.Project, error) {
	if seq, ok := RefSeq(idOrSeq); ok {
		return projects.GetProjectBySeq(ctx, seq)
	}
	return projects.GetProject(ctx, idOrSeq)
}

// RefSeq reports whether ref is a plain positive integer — the public seq
// addressing form ("1", "42").
func RefSeq(ref string) (int, bool) {
	if ref == "" || len(ref) > 18 {
		return 0, false
	}
	for i := 0; i < len(ref); i++ {
		if ref[i] < '0' || ref[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(ref)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// StringSliceOf normalizes a JSON-decoded value into a []string. Accepts
// []string, []any (strings only) and a bare string.
func StringSliceOf(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		return []string{t}
	}
	return nil
}

// EgressFromProject parses a project egress map into a merger policy; nil or
// unparseable maps fall back to the safe default.
func EgressFromProject(m map[string]any) *merger.EgressPolicy {
	if m == nil {
		return merger.DefaultEgress()
	}
	e := merger.DefaultEgress()
	if v, ok := m["deny_private"].(bool); ok {
		e.DenyPrivate = v
	}
	if v, ok := m["deny_metadata"].(bool); ok {
		e.DenyMetadata = v
	}
	for _, raw := range StringSliceOf(m["allow_cidrs"]) {
		if p, err := netip.ParsePrefix(raw); err == nil {
			e.AllowCIDRs = append(e.AllowCIDRs, p.Masked())
		}
	}
	for _, raw := range StringSliceOf(m["deny_cidrs"]) {
		if p, err := netip.ParsePrefix(raw); err == nil {
			e.DenyCIDRs = append(e.DenyCIDRs, p.Masked())
		}
	}
	return e
}
