package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestPolicyServiceCRUDAndScanDefault(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_a", Name: "a"}))
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_b", Name: "b"}))
	svc := rules.NewPolicyService(st, st)

	created, err := svc.Create(ctx, "1", rules.PolicyRequest{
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

	_, err = svc.Create(ctx, "proj_a", rules.PolicyRequest{Name: "careful", Spec: json.RawMessage(`{}`)})
	require.ErrorIs(t, err, model.ErrConflict)
	otherProject, err := svc.Create(ctx, "proj_b", rules.PolicyRequest{Name: "careful"})
	require.NoError(t, err, "the same name is valid in another project")
	require.Equal(t, policy.PresetNormal, otherProject.Preset, "empty preset defaults to normal")
	var emptySpec policy.ScanPolicy
	require.NoError(t, json.Unmarshal(otherProject.Spec, &emptySpec))
	require.Empty(t, emptySpec.Name)
	require.Empty(t, emptySpec.Execution)

	alpha, err := svc.Create(ctx, "proj_a", rules.PolicyRequest{Name: "alpha", Preset: "custom", Spec: json.RawMessage(`{}`)})
	require.NoError(t, err)
	list, err := svc.List(ctx, "proj_a")
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, "alpha", list[0].Name)
	require.Equal(t, "careful", list[1].Name)

	createdAt := created.CreatedAt
	updated, err := svc.Update(ctx, "proj_a", "careful", rules.PolicyRequest{
		Name: "renamed", Preset: "stealth", Spec: json.RawMessage(`{"capability":{"dns":{"drop_wildcard":true}}}`),
	})
	require.NoError(t, err)
	require.Equal(t, created.ID, updated.ID)
	// TIMESTAMPTZ stores microsecond precision; the in-memory create result
	// may still carry the original nanosecond component.
	require.WithinDuration(t, createdAt, updated.CreatedAt, time.Microsecond, "update keeps created_at")
	require.Equal(t, "renamed", updated.Name)
	_, err = svc.Get(ctx, "proj_a", "careful")
	require.ErrorIs(t, err, model.ErrNotFound)

	_, err = svc.Update(ctx, "proj_a", alpha.ID, rules.PolicyRequest{Name: "renamed", Spec: json.RawMessage(`{}`)})
	require.ErrorIs(t, err, model.ErrConflict)

	require.NoError(t, svc.Delete(ctx, "proj_a", "renamed"))
	require.ErrorIs(t, svc.Delete(ctx, "proj_a", "renamed"), model.ErrNotFound)
	_, err = svc.Get(ctx, "proj_b", otherProject.ID)
	require.NoError(t, err, "deleting in one project leaves the other untouched")
}

func TestPolicyServiceValidationErrors(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_a", Name: "a"}))
	svc := rules.NewPolicyService(st, st)

	for _, tc := range []struct {
		name string
		req  rules.PolicyRequest
	}{
		{name: "missing name", req: rules.PolicyRequest{Spec: json.RawMessage(`{}`)}},
		{name: "unknown preset", req: rules.PolicyRequest{Name: "x", Preset: "turbo", Spec: json.RawMessage(`{}`)}},
		{name: "null spec", req: rules.PolicyRequest{Name: "x", Spec: json.RawMessage(`null`)}},
		{name: "array spec", req: rules.PolicyRequest{Name: "x", Spec: json.RawMessage(`[]`)}},
		{name: "malformed spec", req: rules.PolicyRequest{Name: "x", Spec: json.RawMessage(`{`)}},
		{name: "trailing value", req: rules.PolicyRequest{Name: "x", Spec: json.RawMessage(`{} {}`)}},
		{name: "unknown field", req: rules.PolicyRequest{Name: "x", Spec: json.RawMessage(`{"http":{}}`)}},
		{name: "invalid scope", req: rules.PolicyRequest{Name: "x", Spec: json.RawMessage(`{"target":{"scope_enforcement":"loose"}}`)}},
		{name: "negative execution", req: rules.PolicyRequest{Name: "x", Spec: json.RawMessage(`{"execution":{"resolve":{"concurrency":-1}}}`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Create(ctx, "proj_a", tc.req)
			require.Error(t, err)
			require.True(t, contract.IsValidation(err), "%T: %v", err, err)
		})
	}

	_, err := svc.Create(ctx, "", rules.PolicyRequest{Name: "x"})
	require.True(t, contract.IsValidation(err))
	_, err = svc.Get(ctx, "proj_a", " ")
	require.True(t, contract.IsValidation(err))
	_, err = svc.Get(ctx, "proj_missing", "x")
	require.True(t, errors.Is(err, model.ErrNotFound))
}
