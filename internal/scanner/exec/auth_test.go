package exec

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/policy"
)

func TestAuthHeaders(t *testing.T) {
	// No auth → nil (nothing to inject).
	require.Nil(t, authHeaders(jobPolicy{}))

	jp := jobPolicy{Auth: &policy.AuthOptions{
		Headers: map[string]string{"Authorization": "Bearer t"},
		Cookies: "session=1; token=2",
	}}
	got := authHeaders(jp)
	require.Equal(t, "Bearer t", got["Authorization"])
	require.Equal(t, "session=1; token=2", got["Cookie"], "cookies fold into a Cookie header")

	// Blank keys/values are dropped.
	blank := authHeaders(jobPolicy{Auth: &policy.AuthOptions{Headers: map[string]string{" ": "x", "A": "  "}}})
	require.Nil(t, blank)
}
