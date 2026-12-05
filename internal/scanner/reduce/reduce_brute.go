package reduce

import (
	"net/netip"
	"strings"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
)

func init() {
	// brute (weak-password credential brute): each confirmed hit becomes a
	// Secret finding — the SAME credential-material finding type the
	// sensitive_scan engine uses for mined credentials. Rationale:
	//   - the hit IS credential material (the working password), so the
	//     platform masking policy (asset.MaskSecretValue) applies to the
	//     viewer surface with zero extra plumbing;
	//   - the raw password deliberately rides the finding VALUE, never attrs,
	//     so no cleartext credential leaks through the attribute store.
	// Host/port/service/username live in attrs (right-wins merge keeps the
	// latest observation); every hit is additionally recorded as an
	// observation, so per-host history survives asset-level dedup of two
	// hosts sharing one dictionary password.
	Register("brute", func(a any) []asset.Finding { return Brute(a.(capability.BruteResult)) })
}

// Brute reduces a confirmed weak-password hit to a credential (Secret)
// finding with a reversed has_vuln edge on the affected host (a working
// weak credential is a vulnerability of that host).
func Brute(r capability.BruteResult) []asset.Finding {
	if r.Host == "" || r.Port <= 0 || r.Username == "" || r.Password == "" {
		return nil
	}
	attrs := map[string]any{
		"kind":     "weak_password",
		"username": r.Username,
		"host":     r.Host,
		"port":     r.Port,
	}
	if svc := strings.ToLower(strings.TrimSpace(r.Service)); svc != "" {
		attrs["service"] = svc
	}
	if banner := strings.TrimSpace(r.Banner); banner != "" {
		attrs["banner"] = banner
	}
	f := asset.Finding{
		Type:   asset.TypeSecret,
		Value:  r.Password,
		Attrs:  attrs,
		Source: "brute",
	}
	// subject has_vuln credential (reversed edge, vuln reducer convention):
	// the affected subject is the attacked host — IP literal when the target
	// was an IP (the normal fingerprinted-service path), otherwise the
	// hostname as a subdomain ref.
	ref := asset.Ref{Value: r.Host, Type: asset.TypeSubdomain}
	if ip, err := netip.ParseAddr(strings.Trim(r.Host, "[]")); err == nil {
		ref.Type = asset.TypeIP
		ref.Value = ip.Unmap().String()
	}
	f.Relations = append(f.Relations, asset.FindingRelation{
		Relation: asset.RelHasVuln,
		Target:   ref,
		Reversed: true, // edge: host has_vuln secret
	})
	return []asset.Finding{f}
}
