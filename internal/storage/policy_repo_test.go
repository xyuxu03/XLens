package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestPolicyStoreConformance runs the same repository contract against the
// PostgreSQL test store and mem, including project-scoped uniqueness and
// stable model errors.
func TestPolicyStoreConformance(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(*testing.T) (model.PolicyStore, asset.ProjectStore)
	}{
		{name: "pg", open: func(t *testing.T) (model.PolicyStore, asset.ProjectStore) {
			st, _ := newStore(t)
			return st, st
		}},
		{name: "mem", open: func(t *testing.T) (model.PolicyStore, asset.ProjectStore) {
			st := storagetest.Open(t)
			return st, st
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, projects := tc.open(t)
			now := time.Now().UTC().Truncate(time.Microsecond)
			require.NoError(t, projects.CreateProject(ctx, &asset.Project{ID: "proj_a", Name: "a", CreatedAt: now}))
			require.NoError(t, projects.CreateProject(ctx, &asset.Project{ID: "proj_b", Name: "b", CreatedAt: now}))

			missing := &model.PolicyDefinition{ID: "pol_missing", ProjectID: "proj_missing", Name: "x", Preset: "normal", Spec: []byte(`{}`), CreatedAt: now}
			require.ErrorIs(t, store.CreatePolicy(ctx, missing), model.ErrNotFound)

			zeta := &model.PolicyDefinition{
				ID: "pol_zeta", ProjectID: "proj_a", Name: "zeta", Preset: "normal",
				Spec: []byte(`{"execution":{"resolve":{"concurrency":7}}}`), CreatedAt: now,
			}
			require.NoError(t, store.CreatePolicy(ctx, zeta))

			got, err := store.GetPolicy(ctx, zeta.ID)
			require.NoError(t, err)
			require.Equal(t, zeta.ProjectID, got.ProjectID)
			require.Equal(t, zeta.Name, got.Name)
			require.JSONEq(t, string(zeta.Spec), string(got.Spec))
			require.True(t, got.CreatedAt.Equal(now))

			byName, err := store.GetPolicyByName(ctx, "proj_a", "zeta")
			require.NoError(t, err)
			require.Equal(t, zeta.ID, byName.ID)
			_, err = store.GetPolicyByName(ctx, "proj_b", "zeta")
			require.ErrorIs(t, err, model.ErrNotFound)

			// Name uniqueness is project-local; primary keys remain global.
			duplicateName := &model.PolicyDefinition{ID: "pol_dup_name", ProjectID: "proj_a", Name: "zeta", Preset: "normal", Spec: []byte(`{}`), CreatedAt: now}
			require.ErrorIs(t, store.CreatePolicy(ctx, duplicateName), model.ErrConflict)
			duplicateID := &model.PolicyDefinition{ID: zeta.ID, ProjectID: "proj_b", Name: "other", Preset: "normal", Spec: []byte(`{}`), CreatedAt: now}
			require.ErrorIs(t, store.CreatePolicy(ctx, duplicateID), model.ErrConflict)
			sameNameOtherProject := &model.PolicyDefinition{ID: "pol_b_zeta", ProjectID: "proj_b", Name: "zeta", Preset: "stealth", Spec: []byte(`{}`), CreatedAt: now}
			require.NoError(t, store.CreatePolicy(ctx, sameNameOtherProject))

			alpha := &model.PolicyDefinition{ID: "pol_alpha", ProjectID: "proj_a", Name: "alpha", Preset: "custom", Spec: []byte(`{}`), CreatedAt: now.Add(time.Second)}
			require.NoError(t, store.CreatePolicy(ctx, alpha))
			list, err := store.ListPolicies(ctx, "proj_a")
			require.NoError(t, err)
			require.Len(t, list, 2)
			require.Equal(t, "alpha", list[0].Name)
			require.Equal(t, "zeta", list[1].Name)

			// Returned specs are copies rather than aliases into repository state.
			list[0].Spec[0] = '['
			again, err := store.GetPolicy(ctx, alpha.ID)
			require.NoError(t, err)
			require.JSONEq(t, `{}`, string(again.Spec))

			got.Name = "renamed"
			got.Preset = "aggressive"
			got.Spec = []byte(`{"target":{"max_targets":42}}`)
			got.ProjectID = "proj_b"           // ownership is immutable on update
			got.CreatedAt = now.Add(time.Hour) // creation time is immutable too
			require.NoError(t, store.UpdatePolicy(ctx, got))
			updated, err := store.GetPolicy(ctx, zeta.ID)
			require.NoError(t, err)
			require.Equal(t, "renamed", updated.Name)
			require.Equal(t, "aggressive", updated.Preset)
			require.Equal(t, "proj_a", updated.ProjectID)
			require.True(t, updated.CreatedAt.Equal(now))
			require.JSONEq(t, `{"target":{"max_targets":42}}`, string(updated.Spec))

			updated.Name = "zeta" // conflicts with proj_b only if ownership moved; it did not
			require.NoError(t, store.UpdatePolicy(ctx, updated))
			updated.Name = "alpha"
			require.ErrorIs(t, store.UpdatePolicy(ctx, updated), model.ErrConflict)

			require.NoError(t, store.DeletePolicy(ctx, alpha.ID))
			_, err = store.GetPolicy(ctx, alpha.ID)
			require.ErrorIs(t, err, model.ErrNotFound)
			require.ErrorIs(t, store.DeletePolicy(ctx, alpha.ID), model.ErrNotFound)

			// Deleting a project cascades only its own definitions.
			require.NoError(t, projects.DeleteProject(ctx, "proj_a"))
			_, err = store.GetPolicy(ctx, zeta.ID)
			require.ErrorIs(t, err, model.ErrNotFound)
			remaining, err := store.ListPolicies(ctx, "proj_b")
			require.NoError(t, err)
			require.Len(t, remaining, 1)
			require.Equal(t, sameNameOtherProject.ID, remaining[0].ID)
		})
	}
}
