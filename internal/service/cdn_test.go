package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/cdn"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestCDNServiceCRUDSnapshotAndMatch(t *testing.T) {
	ctx := context.Background()
	store := storagetest.Open(t)
	svc := rules.NewCDNService(store)

	rule := &cdn.Rule{
		Provider:      "  Example CDN ",
		CIDRs:         []string{"203.0.113.9/24"},
		CNAMESuffixes: []string{".CDN.Example.NET."},
		Enabled:       true,
	}
	require.NoError(t, svc.Create(ctx, rule))
	require.NotEmpty(t, rule.ID)
	require.False(t, rule.CreatedAt.IsZero())
	require.Equal(t, rule.CreatedAt, rule.UpdatedAt)
	require.Equal(t, "Example CDN", rule.Provider)
	require.Equal(t, []string{"203.0.113.0/24"}, rule.CIDRs)
	require.Equal(t, []string{"cdn.example.net"}, rule.CNAMESuffixes)

	provider, ok := svc.Match([]string{"203.0.113.200"}, nil)
	require.True(t, ok)
	require.Equal(t, "Example CDN", provider)
	provider, ok = svc.Match(nil, []string{"WWW.CDN.EXAMPLE.NET."})
	require.True(t, ok)
	require.Equal(t, "Example CDN", provider)
	_, ok = svc.Match([]string{"203.0.114.1"}, []string{"notcdn.example.net"})
	require.False(t, ok)

	got, err := svc.Get(ctx, rule.ID)
	require.NoError(t, err)
	got.CIDRs[0] = "198.51.100.0/24" // reads are detached from the mem store
	again, err := svc.Get(ctx, rule.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"203.0.113.0/24"}, again.CIDRs)
	got = again

	createdAt := got.CreatedAt
	got.Provider = "Disabled CDN"
	got.Enabled = false
	got.CreatedAt = time.Time{} // created_at is immutable on update
	require.NoError(t, svc.Update(ctx, got))
	_, ok = svc.Match([]string{"203.0.113.200"}, nil)
	require.False(t, ok)
	got, err = svc.Get(ctx, rule.ID)
	require.NoError(t, err)
	require.Equal(t, createdAt, got.CreatedAt)
	require.False(t, got.Enabled)

	got.Provider = "Updated CDN"
	got.Enabled = true
	require.NoError(t, svc.Update(ctx, got))
	provider, ok = svc.Match([]string{"203.0.113.200"}, nil)
	require.True(t, ok)
	require.Equal(t, "Updated CDN", provider)

	second := &cdn.Rule{Provider: "Second", CNAMESuffixes: []string{"second.example"}, Enabled: true}
	require.NoError(t, svc.Create(ctx, second))
	listed, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 2)

	deleted, err := svc.Delete(ctx, []string{rule.ID, second.ID, rule.ID, "missing"})
	require.NoError(t, err)
	require.Equal(t, 2, deleted)
	_, ok = svc.Match([]string{"203.0.113.200"}, []string{"x.second.example"})
	require.False(t, ok)
	listed, err = svc.List(ctx)
	require.NoError(t, err)
	require.Empty(t, listed)

	_, err = svc.Get(ctx, rule.ID)
	require.ErrorIs(t, err, model.ErrNotFound)
}

func TestCDNServiceRejectsInvalidRule(t *testing.T) {
	ctx := context.Background()
	svc := rules.NewCDNService(storagetest.Open(t))
	require.Error(t, svc.Create(ctx, &cdn.Rule{Provider: "bad", CIDRs: []string{"203.0.113.1"}, Enabled: true}))
	rules, err := svc.List(ctx)
	require.NoError(t, err)
	require.Empty(t, rules)
}
