package storage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/cdn"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func TestCDNRepoCRUD(t *testing.T) {
	store, ctx := newStore(t)
	// TIMESTAMPTZ has microsecond precision; truncate the fixture so the
	// round-trip comparison is exact.
	now := time.Now().UTC().Truncate(time.Microsecond)
	rule := &cdn.Rule{
		ID: "cdn-test", Provider: " Example CDN ",
		CIDRs: []string{"203.0.113.8/24"}, CNAMESuffixes: []string{".CDN.Example.NET."},
		Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateCDNRule(ctx, rule))
	require.Equal(t, "Example CDN", rule.Provider)
	require.Equal(t, []string{"203.0.113.0/24"}, rule.CIDRs)
	require.Equal(t, []string{"cdn.example.net"}, rule.CNAMESuffixes)

	got, err := store.GetCDNRule(ctx, rule.ID)
	require.NoError(t, err)
	require.Equal(t, rule.ID, got.ID)
	require.Equal(t, "Example CDN", got.Provider)
	require.Equal(t, []string{"203.0.113.0/24"}, got.CIDRs)
	require.Equal(t, []string{"cdn.example.net"}, got.CNAMESuffixes)
	require.True(t, got.Enabled)
	require.True(t, got.CreatedAt.Equal(now))
	require.True(t, got.UpdatedAt.Equal(now))

	got.Provider = "Updated"
	got.CIDRs = []string{"2001:db8::1/32"}
	got.CNAMESuffixes = nil
	got.Enabled = false
	got.CreatedAt = time.Time{} // SQL does not update created_at
	got.UpdatedAt = now.Add(time.Minute)
	require.NoError(t, store.UpdateCDNRule(ctx, got))

	got, err = store.GetCDNRule(ctx, rule.ID)
	require.NoError(t, err)
	require.Equal(t, "Updated", got.Provider)
	require.Equal(t, []string{"2001:db8::/32"}, got.CIDRs)
	require.Empty(t, got.CNAMESuffixes)
	require.False(t, got.Enabled)
	require.True(t, got.CreatedAt.Equal(now))
	require.True(t, got.UpdatedAt.Equal(now.Add(time.Minute)))

	second := &cdn.Rule{Provider: "Second", CNAMESuffixes: []string{"second.example"}, Enabled: true, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, store.CreateCDNRule(ctx, second))
	require.NotEmpty(t, second.ID)
	listed, err := store.ListCDNRules(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 2)

	deleted, err := store.DeleteCDNRules(ctx, []string{rule.ID, second.ID, rule.ID, "missing"})
	require.NoError(t, err)
	require.Equal(t, 2, deleted)
	listed, err = store.ListCDNRules(ctx)
	require.NoError(t, err)
	require.Empty(t, listed)

	_, err = store.GetCDNRule(ctx, rule.ID)
	require.ErrorIs(t, err, model.ErrNotFound)
	require.ErrorIs(t, store.UpdateCDNRule(ctx, &cdn.Rule{ID: "missing", Provider: "x", CIDRs: []string{"203.0.113.0/24"}}), model.ErrNotFound)
	require.Error(t, store.CreateCDNRule(ctx, &cdn.Rule{Provider: "bad", CIDRs: []string{"203.0.113.1"}}))
}
