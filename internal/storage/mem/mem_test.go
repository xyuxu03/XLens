package mem_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

// Event retention parity with the SQLite store (ADR 0007).
func TestEventRetention(t *testing.T) {
	s := mem.New()
	ctx := context.Background()
	now := time.Now()
	old := now.Add(-48 * time.Hour)

	_, err := s.AppendEvent(ctx, &model.ScanEvent{ScanID: "s1", Type: "scan.started", CreatedAt: old})
	require.NoError(t, err)
	_, err = s.AppendEvent(ctx, &model.ScanEvent{ScanID: "s1", Type: "stage.started", CreatedAt: now})
	require.NoError(t, err)
	_, err = s.AppendEvent(ctx, &model.ScanEvent{ScanID: "s2", Type: "scan.completed", CreatedAt: old})
	require.NoError(t, err)

	n, err := s.PruneEvents(ctx, now.Add(-24*time.Hour))
	require.NoError(t, err)
	require.EqualValues(t, 2, n)

	evs, err := s.ListEvents(ctx, "s1", 0, 0)
	require.NoError(t, err)
	require.Len(t, evs, 1)
	require.Equal(t, "stage.started", evs[0].Type)

	// s2 has no events left: the scan key disappears entirely.
	evs2, err := s.ListEvents(ctx, "s2", 0, 0)
	require.NoError(t, err)
	require.Empty(t, evs2)

	// Idempotent.
	n, err = s.PruneEvents(ctx, now.Add(-24*time.Hour))
	require.NoError(t, err)
	require.EqualValues(t, 0, n)
}
