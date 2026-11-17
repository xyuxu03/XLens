package platform

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRuntimeConfigUsesConfiguredDefaultPreset(t *testing.T) {
	svc := NewRuntimeConfigService(nil).WithDefaultPreset("aggressive")
	cfg, err := svc.Config(context.Background())
	require.NoError(t, err)
	require.Equal(t, "aggressive", cfg.DefaultPreset)
}
