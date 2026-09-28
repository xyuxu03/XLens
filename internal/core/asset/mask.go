// Secret masking: viewer-role principals must not see secret asset material
// (D6 JS secret mining) in cleartext. The rule keeps the first 4 and last 2
// runes (enough to identify which key it is, like GitHub token listings) and
// hides the middle; short secrets are fully masked so nothing leaks.
package asset

import "strings"

// secretMaskFill is the filler between the kept prefix/suffix (a display
// marker, not credential material — gosec G101 false positive).
const secretMaskFill = "…‹masked›…" // #nosec G101 -- display filler, not a credential

// MaskSecretValue renders the masked display form of a secret.
func MaskSecretValue(v string) string {
	r := []rune(strings.TrimSpace(v))
	if len(r) < 8 {
		return "******"
	}
	return string(r[:4]) + secretMaskFill + string(r[len(r)-2:])
}

// MaskedAssets returns a masked copy of in: every secret asset's Value is
// replaced by its masked form and its attrs are scrubbed of the raw match
// context (which embeds the secret inline); other assets pass through
// unchanged. The input slice and its elements are never mutated (shared
// store objects).
func MaskedAssets(in []*Asset) []*Asset {
	out := make([]*Asset, len(in))
	for i, a := range in {
		out[i] = MaskedAsset(a)
	}
	return out
}

// MaskedAsset returns the masked display copy of one asset (secret values
// only; other types are returned as-is).
func MaskedAsset(a *Asset) *Asset {
	if a == nil || a.Type != TypeSecret {
		return a
	}
	c := *a
	c.Value = MaskSecretValue(a.Value)
	if len(a.Attrs) > 0 {
		attrs := make(map[string]any, len(a.Attrs))
		for k, v := range a.Attrs {
			attrs[k] = v
		}
		// The raw match context embeds the secret itself — viewers keep the
		// non-sensitive kind/from only.
		delete(attrs, "context")
		c.Attrs = attrs
	}
	return &c
}
