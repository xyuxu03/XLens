package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// countingJobStore records how materialization reaches the persistence layer.
type countingJobStore struct {
	*storage.Store
	mu      sync.Mutex
	single  int
	batches []int
}

func (s *countingJobStore) EnqueueJob(ctx context.Context, j *model.Job) (bool, error) {
	s.mu.Lock()
	s.single++
	s.mu.Unlock()
	return s.Store.EnqueueJob(ctx, j)
}

func (s *countingJobStore) EnqueueJobs(ctx context.Context, jobs []*model.Job) (int, error) {
	s.mu.Lock()
	s.batches = append(s.batches, len(jobs))
	s.mu.Unlock()
	return s.Store.EnqueueJobs(ctx, jobs)
}

// TestEnqueueBatchesUsesOneTransactionalBatch: a stage's chunks must be
// inserted with a single EnqueueJobs call, not one auto-commit EnqueueJob per
// chunk. A second identical pass must dedupe to zero created jobs.
func TestEnqueueBatchesUsesOneTransactionalBatch(t *testing.T) {
	store := storagetest.Open(t)
	ctx := context.Background()
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	stage, err := store.GetStage(ctx, "st-s1")
	require.NoError(t, err)

	counted := &countingJobStore{Store: store}
	sch := New(store, queue.New(counted), Config{PollInterval: 5 * time.Millisecond}, nil)

	records := make([]json.RawMessage, 0, 250)
	for i := 0; i < 250; i++ {
		records = append(records, json.RawMessage(fmt.Sprintf(`{"name":"host%03d.example.com"}`, i)))
	}
	created, err := sch.enqueueBatches(ctx, &model.Scan{ID: "s1"}, stage, "resolve_names", records, 100)
	require.NoError(t, err)
	require.Equal(t, 3, created)

	counted.mu.Lock()
	require.Zero(t, counted.single, "materialization must not fall back to per-job inserts")
	require.Equal(t, []int{3}, counted.batches, "one transactional batch per stage")
	counted.mu.Unlock()

	jobs, err := store.ListJobsByStage(ctx, "st-s1")
	require.NoError(t, err)
	require.Len(t, jobs, 3)

	// Replaying the same chunks dedupes against the inserted jobs.
	created, err = sch.enqueueBatches(ctx, &model.Scan{ID: "s1"}, stage, "resolve_names", records, 100)
	require.NoError(t, err)
	require.Zero(t, created)
	counted.mu.Lock()
	require.Equal(t, []int{3, 3}, counted.batches)
	counted.mu.Unlock()
}
