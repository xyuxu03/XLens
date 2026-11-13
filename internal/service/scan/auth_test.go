package scan

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/project"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestValidateAuth(t *testing.T) {
	// nil / empty → nil (clears the block).
	got, err := project.ValidateAuth(nil)
	require.NoError(t, err)
	require.Nil(t, got)

	// Well-formed payload is normalized (trimmed, empties dropped).
	got, err = project.ValidateAuth(map[string]any{
		"headers": map[string]any{"Authorization": "Bearer t", " ": "x", "A": ""},
		"cookies": "  s=1  ",
	})
	require.NoError(t, err)
	require.Equal(t, "s=1", got["cookies"])
	h := got["headers"].(map[string]any)
	require.Len(t, h, 1)
	require.Equal(t, "Bearer t", h["Authorization"])

	// Bad shapes are rejected.
	_, err = project.ValidateAuth(map[string]any{"headers": "not-a-map"})
	require.Error(t, err)
	require.True(t, contract.IsValidation(err))

	_, err = project.ValidateAuth(map[string]any{"cookies": 123})
	require.Error(t, err)
	require.True(t, contract.IsValidation(err))

	_, err = project.ValidateAuth(map[string]any{"headers": map[string]any{"A": 5}})
	require.Error(t, err)

	_, err = project.ValidateAuth(map[string]any{"bogus": "x"})
	require.Error(t, err)
	require.ErrorContains(t, err, "unknown key bogus")
}

func TestAuthFromProject(t *testing.T) {
	// No config → empty.
	require.True(t, authFromProject(&asset.Project{}).Empty())
	require.True(t, authFromProject(nil).Empty())

	// config.auth → typed options.
	p := &asset.Project{Config: map[string]any{
		"auth": map[string]any{
			"headers": map[string]any{"X-API-Key": "abc"},
			"cookies": "s=1",
		},
	}}
	a := authFromProject(p)
	require.Equal(t, "s=1", a.Cookies)
	require.Equal(t, map[string]string{"X-API-Key": "abc"}, a.Headers)
	require.False(t, a.Empty())
}

// TestUpdateAuthPersistsAndDrivesAuth covers the service path: auth stored on
// the project is read back into the scan's policy.
func TestUpdateAuthPersistsAndDrivesAuth(t *testing.T) {
	store := storagetest.Open(t)
	ps := project.NewProjectService(store)
	p, err := ps.Create(t.Context(), project.CreateProjectRequest{Name: "auth-it", ScopeDomains: []string{"example.com"}})
	require.NoError(t, err)

	// Set auth.
	updated, err := ps.UpdateAuth(t.Context(), p.ID, map[string]any{
		"headers": map[string]any{"Authorization": "Bearer tok"},
		"cookies": "session=abc",
	})
	require.NoError(t, err)
	require.NotNil(t, updated.Config["auth"])

	// Read back through authFromProject (the scan-time path).
	a := authFromProject(updated)
	require.Equal(t, "Bearer tok", a.Headers["Authorization"])
	require.Equal(t, "session=abc", a.Cookies)

	// A scan carries the auth into the policy snapshot (planner → stage policy).
	// Verify the auth reaches policy.AuthOptions.HeaderPairs shape.
	require.Equal(t, []string{"Authorization: Bearer tok", "Cookie: session=abc"}, policy.AuthOptions{
		Headers: a.Headers, Cookies: a.Cookies,
	}.HeaderPairs())

	// Clearing auth removes it.
	cleared, err := ps.UpdateAuth(t.Context(), p.ID, nil)
	require.NoError(t, err)
	require.Nil(t, cleared.Config["auth"])

	// Invalid payload is rejected (unchanged store).
	_, err = ps.UpdateAuth(t.Context(), p.ID, map[string]any{"headers": "nope"})
	require.Error(t, err)
	require.True(t, contract.IsValidation(err))
}
