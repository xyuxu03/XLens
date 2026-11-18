package exec_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type barrierGenerator struct {
	started chan struct{}
	release chan struct{}
}

func (g *barrierGenerator) Generate(_ context.Context, _ capability.GeneratorQuery, emit func(string) error) error {
	g.started <- struct{}{}
	<-g.release
	return emit("tail.example.com")
}

// One Executor serves concurrent jobs. Each job's tail output batch must be
// flushed independently; a shared pendingFlush would let one job overwrite
// the other and silently drop a stage's records.
func TestSinkConcurrentJobsFlushIndependentTails(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "scan")
	for _, stID := range []string{"stage-a", "stage-b"} {
		require.NoError(t, store.CreateStage(context.Background(), &model.Stage{
			ID: stID, ScanID: "scan", Name: stID, Capability: "generate", Status: model.StageRunning,
		}))
	}
	gen := &barrierGenerator{started: make(chan struct{}, 2), release: make(chan struct{})}
	executor := exec.Generate(gen, exec.GeneratorQuery(policy.ExecutionPolicy{}, policy.BruteforceOptions{})).WithOutputs(store)

	jobs := []*model.Job{
		{ID: "job-a", StageID: "stage-a", ScanID: "scan", Capability: "generate", Inputs: []byte(`[{"name":"example.com"}]`)},
		{ID: "job-b", StageID: "stage-b", ScanID: "scan", Capability: "generate", Inputs: []byte(`[{"name":"example.com"}]`)},
	}
	for i, job := range jobs {
		job.DedupKey = job.ID
		job.MaxAttempts = 1
		job.CreatedAt = time.Now().Add(time.Duration(i) * time.Millisecond)
		created, err := store.EnqueueJob(context.Background(), job)
		require.NoError(t, err)
		require.True(t, created)
		leased, err := store.LeaseJob(context.Background(), "generate", "test", time.Minute)
		require.NoError(t, err)
		require.Equal(t, job.ID, leased.ID)
		job.Attempt = leased.Attempt
		job.LeaseToken = leased.LeaseToken
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(jobs))
	for _, job := range jobs {
		wg.Add(1)
		go func(j *model.Job) {
			defer wg.Done()
			errs <- executor.Execute(context.Background(), j, func(context.Context, asset.Finding) error { return nil })
		}(job)
	}
	<-gen.started
	<-gen.started
	close(gen.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	for _, stageID := range []string{"stage-a", "stage-b"} {
		outputs, err := store.ListStageOutputs(context.Background(), stageID, 0, 10)
		require.NoError(t, err)
		require.Len(t, outputs, 1, "every job must flush its own tail batch")
	}
}
