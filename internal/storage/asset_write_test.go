package storage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// 结果治理：标签增删 + 批量删除（含关联边清理）回归测试。
func TestAssetTagsAndBulkDelete(t *testing.T) {
	st, ctx := newStore(t)
	pid := "proj-governance"
	now := time.Now().UTC()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: pid, Name: "governance", CreatedAt: now}))

	a := &asset.Asset{
		ID: asset.ID(pid, asset.TypeWebApp, "https://example.com"), ProjectID: pid,
		Type: asset.TypeWebApp, Value: "https://example.com",
		Attrs: map[string]any{"status_code": 200}, Tags: []string{}, Source: "test",
		FirstSeen: now, LastSeen: now,
	}
	require.NoError(t, st.UpsertAsset(ctx, a))
	b := &asset.Asset{
		ID: asset.ID(pid, asset.TypeIP, "1.2.3.4"), ProjectID: pid,
		Type: asset.TypeIP, Value: "1.2.3.4", Tags: []string{}, Source: "test",
		FirstSeen: now, LastSeen: now,
	}
	require.NoError(t, st.UpsertAsset(ctx, b))
	require.NoError(t, st.UpsertEdge(ctx, &asset.Edge{
		ID: "e-1", ProjectID: pid, SrcID: a.ID, DstID: b.ID, Relation: asset.RelResolvesTo,
		FirstSeen: now, LastSeen: now,
	}))

	// add tags (dedup) then remove one
	got, err := st.UpdateAssetTags(ctx, a.ID, []string{"入口", "入口", "高价值"}, nil)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"入口", "高价值"}, got.Tags)
	got, err = st.UpdateAssetTags(ctx, a.ID, nil, []string{"高价值"})
	require.NoError(t, err)
	require.Equal(t, []string{"入口"}, got.Tags)

	_, err = st.UpdateAssetTags(ctx, "missing", []string{"x"}, nil)
	require.ErrorIs(t, err, model.ErrNotFound)

	// bulk delete removes the asset and its edges
	n, err := st.DeleteAssets(ctx, []string{a.ID})
	require.NoError(t, err)
	require.Equal(t, 1, n)
	_, err = st.GetAsset(ctx, a.ID)
	require.ErrorIs(t, err, model.ErrNotFound)
	edges, _, err := st.ListAssetEdges(ctx, b.ID)
	require.NoError(t, err)
	require.Empty(t, edges)

	// deleting an unknown id is a no-op, not an error
	n, err = st.DeleteAssets(ctx, []string{"missing"})
	require.NoError(t, err)
	require.Zero(t, n)
}
