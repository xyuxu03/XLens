package exec_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// recordingOutputs captures every flushed stage-output batch.
type recordingOutputs struct {
	mu      sync.Mutex
	records []*model.StageOutput
}

func (r *recordingOutputs) AppendStageOutputs(_ context.Context, batch []*model.StageOutput) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, batch...)
	return int64(len(batch)), nil
}

func (r *recordingOutputs) AppendStageOutput(ctx context.Context, o *model.StageOutput) (int64, error) {
	return r.AppendStageOutputs(ctx, []*model.StageOutput{o})
}

func (r *recordingOutputs) snapshot() []*model.StageOutput {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*model.StageOutput(nil), r.records...)
}

// leaseGenerator blocks each job until the test releases it, so two attempts
// of the same job can be held inside run() simultaneously.
type leaseGenerator struct {
	started chan struct{}
	release map[string]chan struct{}
}

func (g *leaseGenerator) Generate(ctx context.Context, q capability.GeneratorQuery, emit func(string) error) error {
	name := ""
	if len(q.Samples) > 0 {
		name = q.Samples[0]
	}
	g.started <- struct{}{}
	<-g.release[name]
	return emit("tail-" + name + ".example.com")
}

// TestPendingFlushKeyedByLeaseToken: two overlapping attempts of the same job
// (same ID, different lease tokens) must flush independent tail batches. The
// old pendingFlush[job.ID] key let the first attempt to return drain and delete
// the second attempt's emitter, dropping its tail batch.
func TestPendingFlushKeyedByLeaseToken(t *testing.T) {
	outputs := &recordingOutputs{}
	gen := &leaseGenerator{
		started: make(chan struct{}, 2),
		release: map[string]chan struct{}{
			"a": make(chan struct{}),
			"b": make(chan struct{}),
		},
	}
	executor := exec.Generate(gen, exec.GeneratorQuery(policy.ExecutionPolicy{}, policy.BruteforceOptions{})).
		WithOutputs(outputs)

	mkJob := func(token, name string) *model.Job {
		return &model.Job{
			ID:         "job-shared",
			ScanID:     "scan",
			StageID:    "stage",
			Capability: "generate",
			LeaseToken: token,
			Inputs:     []byte(`[{"name":"` + name + `"}]`),
		}
	}
	emit := func(context.Context, asset.Finding) error { return nil }

	aDone := make(chan error, 1)
	bDone := make(chan error, 1)

	// Register attempt B first so its tail flusher exists when attempt A
	// returns; otherwise the old bug would not manifest deterministically.
	go func() { bDone <- executor.Execute(context.Background(), mkJob("token-b", "b"), emit) }()
	<-gen.started
	go func() { aDone <- executor.Execute(context.Background(), mkJob("token-a", "a"), emit) }()
	<-gen.started

	// Attempt A returns and flushes while attempt B is still inside run().
	close(gen.release["a"])
	require.NoError(t, <-aDone)

	close(gen.release["b"])
	require.NoError(t, <-bDone)

	records := outputs.snapshot()
	require.Len(t, records, 2, "each overlapping attempt must flush its own tail batch")
	var joined string
	for _, rec := range records {
		joined += string(rec.Record) + "\n"
	}
	require.Contains(t, joined, "tail-a.example.com", "attempt A tail missing: %s", joined)
	require.Contains(t, joined, "tail-b.example.com", "attempt B tail missing: %s", joined)
}
