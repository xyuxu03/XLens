package exec_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// slowExtractor blocks until its ctx fires, simulating a spec fetch that
// stalls on filtered/dropped hosts. Returns ctx.Err() like the real adapter.
type slowExtractor struct{}

func (slowExtractor) Extract(ctx context.Context, _ capability.ExtractQuery,
	_ func(capability.ExtractCandidate) error, _ func(capability.SecretResult) error, _ func(capability.DomainResult) error, _ func(capability.JSDocumentResult) error) error {
	<-ctx.Done()
	return ctx.Err()
}

// TestAPIExtractBoundedByStageTimeout: the api_extract fetch loop must be
// bounded by the stage budget (policy timeout), not the worker's 4× padded
// job kill. A budget-expired run (parent ctx still alive) is partial success
// — return nil, don't retry — since findings already emitted stay.
func TestAPIExtractBoundedByStageTimeout(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	ex := slowExtractor{}
	job := &model.Job{
		ScanID: "s1", StageID: "st-s1", Capability: "api_extract",
		Inputs: json.RawMessage(`[{"url":"http://example.com/docs","method":"GET","status_code":200}]`),
		// stage budget 120ms; the worker's JobTimeout would be 4× that.
		Policy: json.RawMessage(`{"timeout":120000000,"capability":{},"enforcement":{"egress":{"deny_private":false,"deny_metadata":true}}}`),
	}
	done := make(chan error, 1)
	go func() {
		done <- exec.APIExtract(ex, exec.ExtractQuery(policy.ExecutionPolicy{}, policy.DefaultExtract())).
			WithOutputs(store).Execute(context.Background(), job, mergerEmit(t, store, "api_extract"))
	}()
	select {
	case err := <-done:
		require.NoError(t, err, "budget timeout must be partial success, not an error")
	case <-time.After(2 * time.Second):
		t.Fatal("api_extract job was not bounded by the stage budget — it hung past 2s on a 120ms budget")
	}
}
