package policy

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Preset capability defaults ride the per-stage snapshot (audit P0-1):
// technology detection is on for the velocity presets, and the snapshot
// marshals per capability.
func TestPresetCapabilityDefaults(t *testing.T) {
	for _, name := range []string{PresetStealth, PresetNormal, PresetAggressive} {
		pol, err := Preset(name)
		require.NoError(t, err, name)
		require.True(t, pol.Capability.HTTP.TechDetect, "%s: tech_detect default", name)

		cs, err := pol.CapabilitySnapshot("http_probe")
		require.NoError(t, err, name)
		require.Contains(t, string(cs), `"tech_detect":true`, name)
	}

	// custom preset stays empty (explicit opt-in)
	pol, err := Preset(PresetCustom)
	require.NoError(t, err)
	require.False(t, pol.Capability.HTTP.TechDetect)
	cs, err := pol.CapabilitySnapshot("api_extract")
	require.NoError(t, err)
	require.Equal(t, "{}", string(cs))

	// unknown capability → no snapshot payload
	cs, err = pol.CapabilitySnapshot("nonexistent")
	require.NoError(t, err)
	require.Nil(t, cs)
}

// UnmarshalStrict rejects unknown fields instead of swallowing typos
// (audit P1-4).
func TestUnmarshalStrict(t *testing.T) {
	_, err := UnmarshalStrict([]byte(`{"http":{"tech_detect":true}}`))
	require.ErrorContains(t, err, `unknown field "http"`)

	_, err = UnmarshalStrict([]byte(`{"execution":{"http_probe":{"qps":10}},"capability":{"http":{"tech_detect":true}}}`))
	require.NoError(t, err)
}
