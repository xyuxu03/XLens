package policy

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuthOptionsHeaderPairs(t *testing.T) {
	require.Nil(t, AuthOptions{}.HeaderPairs(), "empty auth renders nothing")

	a := AuthOptions{
		Headers: map[string]string{"X-API-Key": "abc", "Authorization": "Bearer t"},
		Cookies: "session=1; token=2",
	}
	got := a.HeaderPairs()
	require.Equal(t, []string{
		"Authorization: Bearer t",
		"X-API-Key: abc",
		"Cookie: session=1; token=2",
	}, got, "headers sorted, cookie last")

	require.True(t, AuthOptions{Cookies: "x=1"}.Empty() == false)
	require.True(t, AuthOptions{}.Empty())
	require.False(t, AuthOptions{Headers: map[string]string{"A": "b"}}.Empty())
}

// TestMergeCarriesAuth guards that a per-scan override's auth survives the
// preset merge (otherwise scan-level auth would be silently dropped).
func TestMergeCarriesAuth(t *testing.T) {
	base := &ScanPolicy{Name: "normal"}
	over := &ScanPolicy{Auth: AuthOptions{Cookies: "s=1"}}
	out := merge(base, over)
	require.Equal(t, "s=1", out.Auth.Cookies)

	// A later layer without auth keeps the earlier one.
	out2 := merge(out, &ScanPolicy{Name: "x"})
	require.Equal(t, "s=1", out2.Auth.Cookies)
}
