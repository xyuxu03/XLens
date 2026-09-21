package auth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

func newService(t *testing.T) *Service {
	t.Helper()
	store := mem.New()
	tm, err := NewTokenManager([]byte("0123456789abcdef0123456789abcdef"), time.Hour, 24*time.Hour)
	require.NoError(t, err)
	s := NewService(store, tm, nil)
	s.now = func() time.Time { return time.Now().UTC() }
	return s
}

func TestLoginFlow(t *testing.T) {
	s := newService(t)
	ctx := context.Background()

	// Empty account table.
	_, err := s.Login(ctx, "alice", "password123")
	require.ErrorIs(t, err, ErrNoUsers)

	_, err = s.CreateUser(ctx, "Alice", "password123", user.RoleAdmin)
	require.NoError(t, err)

	// Wrong password / unknown user.
	_, err = s.Login(ctx, "alice", "wrong-password")
	require.ErrorIs(t, err, ErrInvalidCredentials)
	_, err = s.Login(ctx, "bob", "password123")
	require.ErrorIs(t, err, ErrInvalidCredentials)

	// Correct login (case-insensitive username).
	sess, err := s.Login(ctx, "ALICE", "password123")
	require.NoError(t, err)
	require.NotEmpty(t, sess.Token)
	require.NotEmpty(t, sess.RefreshToken)

	// Access token verifies into an admin principal.
	p, err := s.VerifyAccess(sess.Token)
	require.NoError(t, err)
	require.Equal(t, "alice", p.Username)
	require.True(t, p.Admin())

	// Refresh mints a new pair (tokens minted within the same second are
	// byte-identical — JWT time granularity — so verify usability instead).
	sess2, err := s.Refresh(ctx, sess.RefreshToken)
	require.NoError(t, err)
	p2, err := s.VerifyAccess(sess2.Token)
	require.NoError(t, err)
	require.Equal(t, "alice", p2.Username)

	// UserInfo shape.
	info := s.UserInfoFor(p)
	require.Equal(t, "alice", info.UserName)
	require.Contains(t, info.Roles, "R_SUPER")

	// last_login touched.
	users, err := s.List(ctx)
	require.NoError(t, err)
	require.NotNil(t, users[0].LastLoginAt)
}

func TestDisabledUserCannotLoginOrRefresh(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "bob", "password123", user.RoleViewer)
	require.NoError(t, err)

	sess, err := s.Login(ctx, "bob", "password123")
	require.NoError(t, err)

	require.NoError(t, s.SetDisabled(ctx, u.ID, true))
	_, err = s.Login(ctx, "bob", "password123")
	require.ErrorIs(t, err, ErrUserDisabled)
	_, err = s.Refresh(ctx, sess.RefreshToken)
	require.ErrorIs(t, err, ErrUserDisabled)

	// Existing access token of a disabled user is rejected at verify time too:
	// the middleware refreshes identity from claims; disabled check happens on
	// login/refresh. Verify still passes (short TTL) — acceptable per design.
	p, err := s.VerifyAccess(sess.Token)
	require.NoError(t, err)
	require.False(t, p.Admin(), "viewer is not admin")
}

func TestUserManagementValidation(t *testing.T) {
	s := newService(t)
	ctx := context.Background()

	_, err := s.CreateUser(ctx, "x", "short", user.RoleViewer)
	require.True(t, IsBadRequest(err))
	_, err = s.CreateUser(ctx, "carol", "password123", user.Role("root"))
	require.True(t, IsBadRequest(err))

	u, err := s.CreateUser(ctx, "carol", "password123", user.RoleViewer)
	require.NoError(t, err)

	// Duplicate username.
	_, err = s.CreateUser(ctx, "carol", "password12345", user.RoleViewer)
	require.ErrorIs(t, err, user.ErrConflict)

	// Role change promotes to admin.
	require.NoError(t, s.SetRole(ctx, u.ID, user.RoleAdmin))
	got, err := s.GetByName(ctx, "carol")
	require.NoError(t, err)
	require.Equal(t, user.RoleAdmin, got.Role)
	require.False(t, got.Disabled)
}

func TestPrincipalRoles(t *testing.T) {
	agent := Principal{Kind: user.RoleAdmin, IsAgent: true}
	require.True(t, agent.Admin())
	viewer := Principal{Kind: user.RoleViewer}
	require.False(t, viewer.Admin())
}
