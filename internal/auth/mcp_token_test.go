package auth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestMCPTokenServiceIssueAuthorizeRevoke covers mint → authorize → revoke
// plus the enabled switch, all against the in-memory token store.
func TestMCPTokenServiceIssueAuthorizeRevoke(t *testing.T) {
	store := storagetest.Open(t)
	svc := NewMCPTokenService(store)
	ctx := context.Background()

	require.True(t, svc.Enabled())
	require.True(t, svc.Available())

	issued, err := svc.Issue(ctx, "opencode")
	require.NoError(t, err)
	require.NotEmpty(t, issued.Plaintext)
	require.Equal(t, "opencode", issued.Name)

	// Authorize succeeds and stamps last-used.
	name, ok := svc.Authorize(ctx, issued.Plaintext)
	require.True(t, ok)
	require.Equal(t, "opencode", name)

	list, err := svc.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.NotNil(t, list[0].LastUsedAt)

	// A random token never authorizes.
	_, ok = svc.Authorize(ctx, "xlens_deadbeef")
	require.False(t, ok)

	// Revoke → authorize fails.
	require.NoError(t, svc.Revoke(ctx, list[0].ID))
	_, ok = svc.Authorize(ctx, issued.Plaintext)
	require.False(t, ok)

	// Unknown revoke.
	require.ErrorIs(t, svc.Revoke(ctx, "mcptok_missing"), user.ErrMCPTokenNotFound)

	// Enable switch.
	svc.SetEnabled(false)
	require.False(t, svc.Enabled())
	svc.SetEnabled(true)
	require.True(t, svc.Enabled())
}

func TestMCPEnabledPersistsAcrossServiceInstances(t *testing.T) {
	store := storagetest.Open(t)
	svc := NewMCPTokenService(store)
	svc.SetEnabled(false)
	require.False(t, NewMCPTokenService(store).Enabled())

	// A write through a new instance is also visible through the old one,
	// which keeps the existing REST gate and tool middleware in sync.
	NewMCPTokenService(store).SetEnabled(true)
	require.True(t, svc.Enabled())
}

// TestMCPAuthorizedPaths verifies the gate accepts console JWTs and
// console-issued tokens, and rejects everything else.
func TestMCPAuthorizedPaths(t *testing.T) {
	store := storagetest.Open(t)
	svc := NewMCPTokenService(store)
	ctx := context.Background()
	issued, err := svc.Issue(ctx, "agent")
	require.NoError(t, err)

	// Console token.
	require.True(t, MCPAuthorized("Bearer "+issued.Plaintext, nil, svc))
	// Wrong / malformed.
	require.False(t, MCPAuthorized("Bearer nope", nil, svc))
	require.False(t, MCPAuthorized("", nil, svc))

	// Fully open when nothing is configured.
	require.True(t, MCPAuthorized("", nil, nil))
}

func TestMCPPrincipalRejectsViewerJWT(t *testing.T) {
	store := storagetest.Open(t)
	tm, err := NewTokenManager([]byte("mcp-viewer-test-secret-0123456789"), time.Hour, 24*time.Hour)
	require.NoError(t, err)
	accounts := NewService(store, tm, nil)
	admin, err := accounts.Register(context.Background(), "admin", "Admin12345")
	require.NoError(t, err)
	_, err = accounts.CreateUser(context.Background(), "viewer", "Viewer12345", user.RoleViewer)
	require.NoError(t, err)
	viewer, err := accounts.Login(context.Background(), "viewer", "Viewer12345")
	require.NoError(t, err)
	tokens := NewMCPTokenService(store)

	require.Nil(t, MCPPrincipal("Bearer "+viewer.Token, accounts, tokens))
	adminPrincipal := MCPPrincipal("Bearer "+admin.Token, accounts, tokens)
	require.NotNil(t, adminPrincipal)
	require.Equal(t, user.RoleSystemAdmin, adminPrincipal.Kind)
}

// TestMCPTokenPatchPolicyPreservesUntouchedFields is the regression for the
// PATCH privilege-expansion bug: a PATCH that only sets allowed_tools used
// to also clear the token's expiry and re-enable a disabled token, because
// UpdatePolicy wrote every field unconditionally. PatchPolicy must touch
// only the fields present in the request.
func TestMCPTokenPatchPolicyPreservesUntouchedFields(t *testing.T) {
	store := storagetest.Open(t)
	svc := NewMCPTokenService(store)
	ctx := context.Background()

	// Issue a token that is restricted, has an expiry, and is disabled.
	restricted := []string{"recon_start", "asset_profile"}
	expires := time.Now().Add(24 * time.Hour)
	issued, err := svc.IssueWithOptions(ctx, "agent", IssueOptions{
		AllowedTools: restricted,
		ExpiresAt:    &expires,
	})
	require.NoError(t, err)

	// Disable it and verify the stored state.
	disabled := true
	require.NoError(t, svc.PatchPolicy(ctx, issued.ID, MCPTokenPolicyPatch{Disabled: &disabled}))
	token := mustGetToken(t, svc, issued.ID)
	require.Equal(t, restricted, token.AllowedTools, "allowed_tools must survive a disabled-only patch")
	require.True(t, token.Disabled, "token must be disabled")
	require.WithinDuration(t, expires, *token.ExpiresAt, time.Second, "expires_at must survive a disabled-only patch")

	// Now patch only allowed_tools to a narrower set; disabled and
	// expires_at must be preserved.
	narrower := []string{"recon_start"}
	require.NoError(t, svc.PatchPolicy(ctx, issued.ID, MCPTokenPolicyPatch{AllowedTools: &narrower}))
	token = mustGetToken(t, svc, issued.ID)
	require.Equal(t, narrower, token.AllowedTools, "allowed_tools must be updated")
	require.True(t, token.Disabled, "disabled must survive an allowed_tools-only patch")
	require.WithinDuration(t, expires, *token.ExpiresAt, time.Second, "expires_at must survive an allowed_tools-only patch")

	// Patch only expires_at; allowed_tools and disabled must be preserved.
	later := time.Now().Add(72 * time.Hour)
	require.NoError(t, svc.PatchPolicy(ctx, issued.ID, MCPTokenPolicyPatch{ExpiresAt: &later}))
	token = mustGetToken(t, svc, issued.ID)
	require.Equal(t, narrower, token.AllowedTools, "allowed_tools must survive an expires_at-only patch")
	require.True(t, token.Disabled, "disabled must survive an expires_at-only patch")
	require.WithinDuration(t, later, *token.ExpiresAt, time.Second, "expires_at must be updated")

	// Empty patch must not error and must not change anything.
	require.NoError(t, svc.PatchPolicy(ctx, issued.ID, MCPTokenPolicyPatch{}))
	token = mustGetToken(t, svc, issued.ID)
	require.Equal(t, narrower, token.AllowedTools)
	require.True(t, token.Disabled)
	require.WithinDuration(t, later, *token.ExpiresAt, time.Second)

	// Patching a missing token fails.
	require.ErrorIs(t, svc.PatchPolicy(ctx, "mcptok_missing", MCPTokenPolicyPatch{Disabled: &disabled}), user.ErrMCPTokenNotFound)
}

func mustGetToken(t *testing.T, svc *MCPTokenService, id string) *user.MCPToken {
	t.Helper()
	list, err := svc.List(context.Background())
	require.NoError(t, err)
	for _, tk := range list {
		if tk.ID == id {
			return tk
		}
	}
	t.Fatalf("token %s not found", id)
	return nil
}
