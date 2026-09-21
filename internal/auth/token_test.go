package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/user"
)

func newTM(t *testing.T) *TokenManager {
	t.Helper()
	tm, err := NewTokenManager([]byte("0123456789abcdef0123456789abcdef"), time.Hour, 24*time.Hour)
	require.NoError(t, err)
	return tm
}

func TestTokenMintAndParse(t *testing.T) {
	tm := newTM(t)
	u := &user.User{ID: "usr_1", Username: "alice", Role: user.RoleAdmin}
	access, refresh, err := tm.Mint(u)
	require.NoError(t, err)
	require.NotEmpty(t, access)
	require.NotEmpty(t, refresh)

	claims, err := tm.Parse(access, TokenTypeAccess)
	require.NoError(t, err)
	require.Equal(t, "usr_1", claims.UserID)
	require.Equal(t, "alice", claims.Username)
	require.Equal(t, user.RoleAdmin, claims.Role)

	_, err = tm.Parse(refresh, TokenTypeAccess)
	require.Error(t, err, "refresh token must not pass as access")
	_, err = tm.Parse(access, TokenTypeRefresh)
	require.Error(t, err, "access token must not pass as refresh")
}

func TestTokenExpired(t *testing.T) {
	tm := newTM(t)
	u := &user.User{ID: "usr_1", Username: "alice", Role: user.RoleViewer}
	access, _, err := tm.Mint(u)
	require.NoError(t, err)
	tm.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	_, err = tm.Parse(access, TokenTypeAccess)
	require.Error(t, err, "expired token must be rejected")
}

func TestTokenWrongSecret(t *testing.T) {
	tm1 := newTM(t)
	tm2, err := NewTokenManager([]byte("ffffffffffffffffffffffffffffffff"), time.Hour, 24*time.Hour)
	require.NoError(t, err)
	u := &user.User{ID: "usr_1", Username: "alice", Role: user.RoleAdmin}
	access, _, err := tm1.Mint(u)
	require.NoError(t, err)
	_, err = tm2.Parse(access, TokenTypeAccess)
	require.Error(t, err)
}

func TestTokenManagerRequiresStrongSecret(t *testing.T) {
	_, err := NewTokenManager([]byte("short"), time.Hour, time.Hour)
	require.Error(t, err)
}
