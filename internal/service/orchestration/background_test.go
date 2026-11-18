package orchestration

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBackgroundShutdownCancelsWaitsAndRejectsNewWork(t *testing.T) {
	bg := NewBackground(context.Background(), nil)
	started := make(chan struct{})
	stopped := make(chan struct{})
	require.True(t, bg.Go("test", func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(stopped)
	}))
	<-started
	require.NoError(t, bg.Shutdown(time.Second))
	<-stopped
	require.False(t, bg.Go("late", func(context.Context) {}))
}
