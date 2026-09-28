package asset

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMaskSecretValue(t *testing.T) {
	require.Equal(t, "AKID…‹masked›…xZ", MaskSecretValue("AKID1234567890abcdefghijxZ"))
	require.Equal(t, "sk-1…‹masked›…9f", MaskSecretValue("sk-1234567890abcdef123456789f"))
	// Short secrets never leak a partial prefix.
	require.Equal(t, "******", MaskSecretValue("short"))
	require.Equal(t, "******", MaskSecretValue("1234567"))
	require.Equal(t, "******", MaskSecretValue(""))
}

func TestMaskedAssetScrubContext(t *testing.T) {
	in := &Asset{
		ID: "a1", Type: TypeSecret, Value: "AKID1234567890wxyz",
		Attrs: map[string]any{"kind": "aws_access_key", "from": "https://x.example.com/app.js", "context": "key=AKID1234567890wxyz;"},
	}
	out := MaskedAsset(in)
	require.Equal(t, "AKID…‹masked›…yz", out.Value)
	require.Equal(t, "aws_access_key", out.Attrs["kind"], "non-sensitive attrs survive")
	require.Equal(t, "https://x.example.com/app.js", out.Attrs["from"])
	require.NotContains(t, out.Attrs, "context", "raw match context embeds the secret itself")
	// The input object is untouched (shared store objects).
	require.Equal(t, "AKID1234567890wxyz", in.Value)
	require.Contains(t, in.Attrs, "context")

	// Non-secret assets pass through unchanged (same pointer, no copy).
	dom := &Asset{ID: "a2", Type: TypeDomain, Value: "example.com"}
	require.Same(t, dom, MaskedAsset(dom))
	require.Nil(t, MaskedAsset(nil))
}

func TestMaskedAssetsSlice(t *testing.T) {
	in := []*Asset{
		{ID: "a1", Type: TypeSecret, Value: "ghp_1234567890abcdefghijklmnop"},
		{ID: "a2", Type: TypeSubdomain, Value: "www.example.com"},
		nil,
	}
	out := MaskedAssets(in)
	require.Len(t, out, 3)
	require.Equal(t, "ghp_…‹masked›…op", out[0].Value)
	require.Same(t, in[1], out[1])
	require.Nil(t, out[2])
	require.Equal(t, "ghp_1234567890abcdefghijklmnop", in[0].Value, "input slice not mutated")
}
