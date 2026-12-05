package rules

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/cdn"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestSeedBuiltinCDNRulesIsIdempotent pins the boot behaviour: the bundled
// provider suffixes are inserted once, a second boot adds nothing, and an
// operator-customized rule with the same provider is never overwritten.
func TestSeedBuiltinCDNRulesIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store := storagetest.Open(t)
	svc := NewCDNService(store)

	presets := []cdn.Rule{
		{Provider: "Cloudflare", CNAMESuffixes: []string{"cloudflare.net"}, Enabled: true},
		{Provider: "Akamai", CNAMESuffixes: []string{"akamai.net"}, Enabled: true},
	}

	added, err := svc.SeedBuiltin(ctx, presets)
	require.NoError(t, err)
	require.Equal(t, 2, added)

	all, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2)

	// Second boot: nothing new.
	added, err = svc.SeedBuiltin(ctx, presets)
	require.NoError(t, err)
	require.Zero(t, added)

	// Operator edits survive: disable the Cloudflare rule, re-seed, and confirm
	// it is neither re-created nor re-enabled.
	cf := findProvider(t, svc, "Cloudflare")
	cf.Enabled = false
	require.NoError(t, svc.Update(ctx, cf))

	added, err = svc.SeedBuiltin(ctx, presets)
	require.NoError(t, err)
	require.Zero(t, added)

	cf = findProvider(t, svc, "Cloudflare")
	require.False(t, cf.Enabled, "seeding must not re-enable an operator-disabled rule")

	all, err = svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2)
}

func findProvider(t *testing.T, svc *CDNService, provider string) *cdn.Rule {
	t.Helper()
	all, err := svc.List(context.Background())
	require.NoError(t, err)
	for i := range all {
		if all[i].Provider == provider {
			return &all[i]
		}
	}
	t.Fatalf("provider %q not found", provider)
	return nil
}

// TestBundledCDNSeedIsValid guards the seed JSON: every preset must pass
// the same validation the REST create path applies.
func TestBundledCDNSeedIsValid(t *testing.T) {
	// seedAssets is installed by TestMain; it points at the repo's seeds.
	data, err := seedAssets.ReadFile("cdn", "cdn.json")
	require.NoError(t, err)

	var presets []cdn.Rule
	require.NoError(t, json.Unmarshal(data, &presets))
	require.NotEmpty(t, presets)

	seen := map[string]struct{}{}
	for i := range presets {
		require.NoError(t, presets[i].Validate(), "preset %q", presets[i].Provider)
		require.NotEmpty(t, presets[i].CNAMESuffixes, "preset %q has no suffixes", presets[i].Provider)
		_, dup := seen[presets[i].Provider]
		require.False(t, dup, "duplicate provider %q", presets[i].Provider)
		seen[presets[i].Provider] = struct{}{}
	}
}
