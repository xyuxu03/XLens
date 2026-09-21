package auth

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPasswordHashAndVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery staple")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(h, "$argon2id$v=19$"))
	require.NotContains(t, h, "correct horse")

	require.True(t, VerifyPassword(h, "correct horse battery staple"))
	require.False(t, VerifyPassword(h, "wrong password"))
	require.False(t, VerifyPassword("garbage", "x"))
	require.False(t, VerifyPassword("$argon2id$v=19$m=65536,t=1,p=2$AAAA$AAAA", "x"))
}

func TestPasswordHashIsSalted(t *testing.T) {
	h1, err := HashPassword("same-password")
	require.NoError(t, err)
	h2, err := HashPassword("same-password")
	require.NoError(t, err)
	require.NotEqual(t, h1, h2, "hashes must be salted")
}
