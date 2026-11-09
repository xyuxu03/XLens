package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/user"
)

func TestMCPPrincipalContext(t *testing.T) {
	_, ok := MCPPrincipalFromContext(context.Background())
	require.False(t, ok)

	principal := &Principal{Kind: user.RoleViewer, Username: "viewer", UserID: "usr_1"}
	ctx := WithMCPPrincipal(context.Background(), principal)
	principal.Kind = user.RoleAdmin // the context keeps an immutable copy
	got, ok := MCPPrincipalFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, user.RoleViewer, got.Kind)
	require.Equal(t, "viewer", got.Username)

	got.Kind = user.RoleSystemAdmin
	again, ok := MCPPrincipalFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, user.RoleViewer, again.Kind)
}
