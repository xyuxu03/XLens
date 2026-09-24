package exec

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// TestJobTimeoutIsAlwaysBounded guards the regression where a capability
// missing from the preset (or the custom preset, which has no Execution map at
// all) produced Timeout=0 → the worker ran with a plain WithCancel and the
// heartbeat renewed the lease forever, stalling the stage permanently.
func TestJobTimeoutIsAlwaysBounded(t *testing.T) {
	// No timeout in the snapshot: fall back to a bounded deadline (4×15m, capped).
	require.Equal(t, time.Hour, JobTimeout(&model.Job{Policy: json.RawMessage(`{}`)}))

	// An explicit capability timeout wins (5s → 4×5s=20s, floored at 2m).
	require.Equal(t, 2*time.Minute, JobTimeout(&model.Job{Policy: json.RawMessage(`{"timeout":5000000000}`)}))

	// A long timeout is capped at an hour.
	require.Equal(t, time.Hour, JobTimeout(&model.Job{Policy: json.RawMessage(`{"timeout":3600000000000}`)}))

	// Corrupt snapshot: the executor fails the job fast, no deadline needed.
	require.Zero(t, JobTimeout(&model.Job{Policy: json.RawMessage(`{not-json`)}))
}

// TestApplyExecutionOverlays proves the per-scan policy (preset + stage
// override) wins over the wiring-time config defaults — the gap that made
// resolve run at the adapter's concurrency 16 with a 15-minute per-query
// timeout while the preset said 200/5s.
func TestApplyExecutionOverlays(t *testing.T) {
	preset := policy.ExecutionPolicy{Concurrency: 200, QPS: 1000, Timeout: 5 * time.Second, BatchSize: 200}

	rq := capability.ResolveQuery{Concurrency: 16, Timeout: 15 * time.Minute}
	applyResolveExecution(&rq, preset)
	require.Equal(t, 200, rq.Concurrency)
	require.Equal(t, 5*time.Second, rq.Timeout)

	hq := capability.ProbeQuery{Threads: 25, Timeout: 15 * time.Minute}
	applyHTTPExecution(&hq, preset)
	require.Equal(t, 200, hq.Threads)
	require.Equal(t, 5*time.Second, hq.Timeout)

	pq := capability.PortScanQuery{Rate: 1000, Timeout: 15 * time.Minute}
	applyPortExecution(&pq, policy.ExecutionPolicy{PPS: 2000, Timeout: 10 * time.Minute})
	require.Equal(t, 2000, pq.Rate)
	require.Equal(t, 10*time.Minute, pq.Timeout)

	cq := capability.CrawlQuery{RateLimit: 0, Timeout: 15 * time.Minute}
	applyCrawlExecution(&cq, policy.ExecutionPolicy{QPS: 150, Timeout: 10 * time.Minute})
	require.Equal(t, 150, cq.RateLimit, "preset QPS becomes the crawl rate limit")
	require.Equal(t, 10*time.Minute, cq.Timeout)

	gq := capability.GeneratorQuery{Limit: 0}
	applyGenerateExecution(&gq, preset)
	require.Equal(t, 200, gq.Limit)
}

// TestApplyExecutionKeepsDefaultsForZeroFields: a zero policy (e.g. a custom
// stage with no override) must not wipe the config defaults.
func TestApplyExecutionKeepsDefaultsForZeroFields(t *testing.T) {
	rq := capability.ResolveQuery{Concurrency: 16, Timeout: 5 * time.Second}
	applyResolveExecution(&rq, policy.ExecutionPolicy{})
	require.Equal(t, 16, rq.Concurrency)
	require.Equal(t, 5*time.Second, rq.Timeout)

	// An explicit rate_limit capability option still wins over the preset QPS.
	cq := capability.CrawlQuery{RateLimit: 42}
	applyCrawlExecution(&cq, policy.ExecutionPolicy{QPS: 150})
	require.Equal(t, 42, cq.RateLimit)
}
