package subfinder

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// TestEnumerateSkipsWhenNoSources locks the explicit-disable behavior: an
// empty source list must not fall back to subfinder's default sources.
func TestEnumerateSkipsWhenNoSources(t *testing.T) {
	a := New(Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	called := false
	err := a.Enumerate(context.Background(), capability.SubdomainQuery{Domain: "example.com"}, func(capability.Subdomain) error {
		called = true
		return nil
	})
	require.NoError(t, err)
	require.False(t, called)
}
