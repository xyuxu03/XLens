package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func newService(t *testing.T) *Service {
	t.Helper()
	store := storagetest.Open(t)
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

	// UserInfo shape: the backend now returns the real role name instead
	// of the legacy R_SUPER alias. The frontend maps system_admin to the
	// static-route super role via VITE_STATIC_SUPER_ROLE.
	info := s.UserInfoFor(p)
	require.Equal(t, "alice", info.UserName)
	require.Contains(t, info.Roles, "admin")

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

	// Existing access is revoked immediately too, not only at login/refresh.
	_, err = s.VerifyAccess(sess.Token)
	require.ErrorIs(t, err, ErrUserDisabled)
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
	require.False(t, agent.CanManageUsers(), "agent credentials cannot manage users")
	sys := Principal{Kind: user.RoleSystemAdmin}
	require.True(t, sys.Admin())
	require.True(t, sys.CanManageUsers())
	viewer := Principal{Kind: user.RoleViewer}
	require.False(t, viewer.Admin())
}

func TestRegisterBootstrap(t *testing.T) {
	s := newService(t)
	ctx := context.Background()

	// Fresh install: not initialized.
	init, err := s.Initialized(ctx)
	require.NoError(t, err)
	require.False(t, init)

	// First registration atomically becomes system_admin (ADR 0007 §6).
	sess, err := s.Register(ctx, "Root", "password123")
	require.NoError(t, err)
	p, err := s.VerifyAccess(sess.Token)
	require.NoError(t, err)
	require.Equal(t, user.RoleSystemAdmin, p.Kind)
	require.True(t, p.CanManageUsers())
	require.True(t, p.Admin())

	init, err = s.Initialized(ctx)
	require.NoError(t, err)
	require.True(t, init)

	// Registration closes once the system_admin exists: further accounts are
	// created by the system_admin (product polish 2026-09).
	_, err = s.Register(ctx, "alice", "password123")
	require.ErrorIs(t, err, ErrRegistrationClosed)
	_, err = s.Register(ctx, "root", "password1234")
	require.ErrorIs(t, err, ErrRegistrationClosed)
	_, err = s.Register(ctx, "bob", "short")
	require.ErrorIs(t, err, ErrRegistrationClosed)
}

func TestAccountChangesRevokeAccessAndRefresh(t *testing.T) {
	tests := []struct {
		name   string
		role   user.Role
		change func(*Service, string) error
	}{
		{name: "password", role: user.RoleAdmin, change: func(s *Service, id string) error {
			return s.SetPassword(context.Background(), id, "new-password123")
		}},
		{name: "demotion", role: user.RoleAdmin, change: func(s *Service, id string) error {
			return s.SetRole(context.Background(), id, user.RoleViewer)
		}},
		{name: "disable", role: user.RoleAdmin, change: func(s *Service, id string) error {
			return s.SetDisabled(context.Background(), id, true)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newService(t)
			u, err := s.CreateUser(context.Background(), "alice", "password123", tt.role)
			require.NoError(t, err)
			sess, err := s.Login(context.Background(), "alice", "password123")
			require.NoError(t, err)
			require.NoError(t, tt.change(s, u.ID))

			_, err = s.VerifyAccess(sess.Token)
			require.Error(t, err, "old access token must be revoked immediately")
			_, err = s.Refresh(context.Background(), sess.RefreshToken)
			require.Error(t, err, "old refresh token must be revoked immediately")
		})
	}
}

func TestConcurrentFirstRegistrationHasSingleWinner(t *testing.T) {
	s := newService(t)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, username := range []string{"root-a", "root-b"} {
		go func() {
			<-start
			_, err := s.Register(context.Background(), username, "password123")
			results <- err
		}()
	}
	close(start)
	var succeeded, closed int
	for range 2 {
		err := <-results
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrRegistrationClosed):
			closed++
		default:
			t.Fatalf("unexpected registration error: %v", err)
		}
	}
	require.Equal(t, 1, succeeded)
	require.Equal(t, 1, closed)
	count, err := s.Count(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestSystemAdminProtected(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	root, err := s.CreateUser(ctx, "root", "password123", user.RoleSystemAdmin)
	require.NoError(t, err)
	u, err := s.CreateUser(ctx, "alice", "password123", user.RoleAdmin)
	require.NoError(t, err)

	// system_admin cannot be demoted or disabled (hard protection).
	require.ErrorIs(t, s.SetRole(ctx, root.ID, user.RoleAdmin), ErrProtected)
	require.ErrorIs(t, s.SetDisabled(ctx, root.ID, true), ErrProtected)

	// Regular accounts are freely manageable.
	require.NoError(t, s.SetRole(ctx, u.ID, user.RoleViewer))
	require.NoError(t, s.SetDisabled(ctx, u.ID, true))

	// Promoting another account to system_admin is allowed.
	require.NoError(t, s.SetRole(ctx, u.ID, user.RoleSystemAdmin))
}
