package exec_test

import (
	"context"
	"encoding/json"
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

// multiSinkExtractor emits a small number (< flushAt) of each result kind so
// every result sits in a sink's unflushed tail batch when run() returns.
type multiSinkExtractor struct {
	apis    int
	secrets int
	domains int
}

func (m multiSinkExtractor) Extract(_ context.Context, _ capability.ExtractQuery,
	emitAPI func(capability.ExtractCandidate) error,
	emitSecret func(capability.SecretResult) error,
	emitDomain func(capability.DomainResult) error,
	_ func(capability.JSDocumentResult) error) error {
	for i := 0; i < m.apis; i++ {
		if err := emitAPI(capability.ExtractCandidate{URL: "http://example.com/api", Method: "GET"}); err != nil {
			return err
		}
	}
	for i := 0; i < m.secrets; i++ {
		if err := emitSecret(capability.SecretResult{Kind: "token", Value: "secret-value"}); err != nil {
			return err
		}
	}
	for i := 0; i < m.domains; i++ {
		if err := emitDomain(capability.DomainResult{Host: "sub.example.com"}); err != nil {
			return err
		}
	}
	return nil
}

// TestAPIExtractFlushesEverySinkTailBatch is the regression for the multi-sink
// tail-batch loss bug. api_extract registers three sinks (api_extract,
// secret_extract, domain_extract) under one job. The old pendingFlush map was
// keyed by job ID alone, so the last-registered sink's flusher overwrote the
// others; every tail batch below flushAt (the common case) was silently
// dropped, losing API/secret/domain stage outputs that downstream stages and
// materialization depend on.
func TestAPIExtractFlushesEverySinkTailBatch(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	job := &model.Job{
		ID:          "job-multi-sink",
		ScanID:      "s1",
		StageID:     "st-s1",
		Capability:  "api_extract",
		Inputs:      json.RawMessage(`[{"url":"http://example.com/docs","method":"GET","status_code":200}]`),
		Policy:      json.RawMessage(`{"timeout":30000000000,"capability":{},"enforcement":{"egress":{"deny_private":false,"deny_metadata":true}}}`),
		MaxAttempts: 1,
	}
	created, err := store.EnqueueJob(context.Background(), job)
	require.NoError(t, err)
	require.True(t, created)
	leased, err := store.LeaseJob(context.Background(), "api_extract", "test", time.Minute)
	require.NoError(t, err)
	require.Equal(t, job.ID, leased.ID)
	job.Attempt = leased.Attempt
	job.LeaseToken = leased.LeaseToken

	ex := multiSinkExtractor{apis: 3, secrets: 2, domains: 5}
	executor := exec.APIExtract(ex, exec.ExtractQuery(policy.ExecutionPolicy{}, policy.DefaultExtract())).WithOutputs(store)

	err = executor.Execute(context.Background(), job, func(_ context.Context, _ asset.Finding) error { return nil })
	require.NoError(t, err)

	// Every sink's tail batch must reach stage_output. The old bug dropped
	// the api_extract and secret_extract tail batches because the
	// domain_extract flusher (registered last) overwrote them in
	// pendingFlush[job.ID].
	outputs, err := store.ListStageOutputs(context.Background(), "st-s1", 0, 100)
	require.NoError(t, err)
	totalEmitted := ex.apis + ex.secrets + ex.domains
	require.Len(t, outputs, totalEmitted, "every sink tail batch must be flushed")

	// Producer sequences must be globally unique per job (no (job_id,
	// producer_seq) collisions across sinks), matching the DB unique index.
	seen := make(map[int64]bool, len(outputs))
	for _, o := range outputs {
		require.False(t, seen[o.ProducerSeq], "duplicate producer_seq %d across sinks", o.ProducerSeq)
		require.NotEmpty(t, o.Record, "record must not be empty")
		seen[o.ProducerSeq] = true
	}
}

// TestAPIExtractFlushesEverySinkAcrossBatchBoundary extends the regression to
// the >flushAt case: each sink exceeds the 256-record batch threshold, so the
// first batch flushes mid-run, but the tail (<256) still must not be lost.
func TestAPIExtractFlushesEverySinkAcrossBatchBoundary(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	job := &model.Job{
		ID:          "job-multi-sink-boundary",
		ScanID:      "s1",
		StageID:     "st-s1",
		Capability:  "api_extract",
		Inputs:      json.RawMessage(`[{"url":"http://example.com/docs","method":"GET","status_code":200}]`),
		Policy:      json.RawMessage(`{"timeout":120000000000,"capability":{},"enforcement":{"egress":{"deny_private":false,"deny_metadata":true}}}`),
		MaxAttempts: 1,
	}
	created, err := store.EnqueueJob(context.Background(), job)
	require.NoError(t, err)
	require.True(t, created)
	leased, err := store.LeaseJob(context.Background(), "api_extract", "test", time.Minute)
	require.NoError(t, err)
	require.Equal(t, job.ID, leased.ID)
	job.Attempt = leased.Attempt
	job.LeaseToken = leased.LeaseToken

	// flushAt is 256; emit 300 of each so each sink flushes one full batch
	// (256) and retains 44 in its tail batch.
	const perSink = 300
	ex := multiSinkExtractor{apis: perSink, secrets: perSink, domains: perSink}
	executor := exec.APIExtract(ex, exec.ExtractQuery(policy.ExecutionPolicy{}, policy.DefaultExtract())).WithOutputs(store)

	err = executor.Execute(context.Background(), job, func(_ context.Context, _ asset.Finding) error { return nil })
	require.NoError(t, err)

	outputs, err := store.ListStageOutputs(context.Background(), "st-s1", 0, 5000)
	require.NoError(t, err)
	require.Len(t, outputs, 3*perSink, "every record across all sinks and tail batches must persist")

	seen := make(map[int64]bool, len(outputs))
	for _, o := range outputs {
		require.False(t, seen[o.ProducerSeq], "duplicate producer_seq across sinks")
		seen[o.ProducerSeq] = true
	}
}
