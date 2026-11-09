package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func TestPolicyServiceCRUDAndScanDefault(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_a", Name: "a"}))
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_b", Name: "b"}))
	svc := service.NewPolicyService(st, st)

	created, err := svc.Create(ctx, "1", service.PolicyRequest{
		Name: "  careful  ", Preset: "normal",
		Spec: json.RawMessage(`{"execution":{"resolve":{"concurrency":7,"qps":25}},"target":{"max_targets":42}}`),
	})
	require.NoError(t, err)
	require.Equal(t, "proj_a", created.ProjectID, "public project seq is resolved")
	require.Equal(t, "careful", created.Name)
	require.Equal(t, "pol_", created.ID[:4])
	require.NotEmpty(t, created.Spec)
	require.False(t, created.CreatedAt.IsZero())

	byID, err := svc.Get(ctx, "proj_a", created.ID)
	require.NoError(t, err)
	require.Equal(t, created.ID, byID.ID)
	byName, err := svc.Resolve(ctx, "proj_a", "careful")
	require.NoError(t, err)
	require.Equal(t, created.ID, byName.ID)
	_, err = svc.Get(ctx, "proj_b", created.ID)
	require.ErrorIs(t, err, model.ErrNotFound, "ids cannot cross the project boundary")

	preset, overlay, err := svc.ScanDefault(ctx, "proj_a", "careful")
	require.NoError(t, err)
	require.Equal(t, policy.PresetNormal, preset)
	require.Equal(t, 7, overlay.Execution["resolve"].Concurrency)
	require.Equal(t, 25.0, overlay.Execution["resolve"].QPS)
	require.Equal(t, 42, overlay.Target.MaxTargets)

	_, err = svc.Create(ctx, "proj_a", service.PolicyRequest{Name: "careful", Spec: json.RawMessage(`{}`)})
	require.ErrorIs(t, err, model.ErrConflict)
	otherProject, err := svc.Create(ctx, "proj_b", service.PolicyRequest{Name: "careful"})
	require.NoError(t, err, "the same name is valid in another project")
	require.Equal(t, policy.PresetNormal, otherProject.Preset, "empty preset defaults to normal")
	var emptySpec policy.ScanPolicy
	require.NoError(t, json.Unmarshal(otherProject.Spec, &emptySpec))
	require.Empty(t, emptySpec.Name)
	require.Empty(t, emptySpec.Execution)

	alpha, err := svc.Create(ctx, "proj_a", service.PolicyRequest{Name: "alpha", Preset: "custom", Spec: json.RawMessage(`{}`)})
	require.NoError(t, err)
	list, err := svc.List(ctx, "proj_a")
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, "alpha", list[0].Name)
	require.Equal(t, "careful", list[1].Name)

	createdAt := created.CreatedAt
	updated, err := svc.Update(ctx, "proj_a", "careful", service.PolicyRequest{
		Name: "renamed", Preset: "stealth", Spec: json.RawMessage(`{"capability":{"dns":{"drop_wildcard":true}}}`),
	})
	require.NoError(t, err)
	require.Equal(t, created.ID, updated.ID)
	require.True(t, updated.CreatedAt.Equal(createdAt), "update keeps created_at")
	require.Equal(t, "renamed", updated.Name)
	_, err = svc.Get(ctx, "proj_a", "careful")
	require.ErrorIs(t, err, model.ErrNotFound)

	_, err = svc.Update(ctx, "proj_a", alpha.ID, service.PolicyRequest{Name: "renamed", Spec: json.RawMessage(`{}`)})
	require.ErrorIs(t, err, model.ErrConflict)

	require.NoError(t, svc.Delete(ctx, "proj_a", "renamed"))
	require.ErrorIs(t, svc.Delete(ctx, "proj_a", "renamed"), model.ErrNotFound)
	_, err = svc.Get(ctx, "proj_b", otherProject.ID)
	require.NoError(t, err, "deleting in one project leaves the other untouched")
}

func TestPolicyServiceValidationErrors(t *testing.T) {
	ctx := context.Background()
	st := mem.New()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_a", Name: "a"}))
	svc := service.NewPolicyService(st, st)

	for _, tc := range []struct {
		name string
		req  service.PolicyRequest
	}{
		{name: "missing name", req: service.PolicyRequest{Spec: json.RawMessage(`{}`)}},
		{name: "unknown preset", req: service.PolicyRequest{Name: "x", Preset: "turbo", Spec: json.RawMessage(`{}`)}},
		{name: "null spec", req: service.PolicyRequest{Name: "x", Spec: json.RawMessage(`null`)}},
		{name: "array spec", req: service.PolicyRequest{Name: "x", Spec: json.RawMessage(`[]`)}},
		{name: "malformed spec", req: service.PolicyRequest{Name: "x", Spec: json.RawMessage(`{`)}},
		{name: "trailing value", req: service.PolicyRequest{Name: "x", Spec: json.RawMessage(`{} {}`)}},
		{name: "unknown field", req: service.PolicyRequest{Name: "x", Spec: json.RawMessage(`{"http":{}}`)}},
		{name: "invalid scope", req: service.PolicyRequest{Name: "x", Spec: json.RawMessage(`{"target":{"scope_enforcement":"loose"}}`)}},
		{name: "negative execution", req: service.PolicyRequest{Name: "x", Spec: json.RawMessage(`{"execution":{"resolve":{"concurrency":-1}}}`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Create(ctx, "proj_a", tc.req)
			require.Error(t, err)
			require.True(t, service.IsValidation(err), "%T: %v", err, err)
		})
	}

	_, err := svc.Create(ctx, "", service.PolicyRequest{Name: "x"})
	require.True(t, service.IsValidation(err))
	_, err = svc.Get(ctx, "proj_a", " ")
	require.True(t, service.IsValidation(err))
	_, err = svc.Get(ctx, "proj_missing", "x")
	require.True(t, errors.Is(err, model.ErrNotFound))
}
