package subfinder

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSourceTimeoutUsesShorterJobOrSourceLimit(t *testing.T) {
	require.Equal(t, 60, sourceTimeout(5*time.Minute, 60))
	require.Equal(t, 30, sourceTimeout(30*time.Second, 60))
	require.Equal(t, 60, sourceTimeout(0, 60))
	require.Equal(t, 45, sourceTimeout(45*time.Second, 0))
}
