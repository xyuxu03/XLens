package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

// TestMCPTokenServiceIssueAuthorizeRevoke covers mint → authorize → revoke
// plus the enabled switch, all against the in-memory token store.
func TestMCPTokenServiceIssueAuthorizeRevoke(t *testing.T) {
	store := mem.New()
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

// TestMCPAuthorizedPaths verifies the gate accepts the static master token,
// console-issued tokens, and rejects everything else.
func TestMCPAuthorizedPaths(t *testing.T) {
	store := mem.New()
	svc := NewMCPTokenService(store)
	ctx := context.Background()
	issued, err := svc.Issue(ctx, "agent")
	require.NoError(t, err)

	// Master token.
	require.True(t, MCPAuthorized("Bearer master", "master", nil, svc))
	// Console token.
	require.True(t, MCPAuthorized("Bearer "+issued.Plaintext, "master", nil, svc))
	// Wrong / malformed.
	require.False(t, MCPAuthorized("Bearer nope", "master", nil, svc))
	require.False(t, MCPAuthorized("", "master", nil, svc))

	// Fully open when nothing is configured.
	require.True(t, MCPAuthorized("", "", nil, nil))
}
