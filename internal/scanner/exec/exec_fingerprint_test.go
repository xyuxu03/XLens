package exec_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// captureFingerprinter records the query it was called with.
type captureFingerprinter struct {
	q        capability.FingerprintQuery
	Err      error
	NoResult bool
}

func (c *captureFingerprinter) Fingerprint(_ context.Context, q capability.FingerprintQuery, emit func(capability.FingerprintResult) error) error {
	c.q = q
	if c.Err != nil {
		return c.Err
	}
	if c.NoResult {
		return nil
	}
	return emit(capability.FingerprintResult{IP: "198.51.100.1", Port: 22, Protocol: "ssh", Transport: "tcp", Version: "OpenSSH_9.0"})
}

// TestFingerprintExecutorEndToEnd: port records flow to the fingerprinter as
// host:port targets, results reduce to a non-HTTP service asset and record an
// observation.
func TestFingerprintExecutorEndToEnd(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	fp := &captureFingerprinter{}
	e := exec.Fingerprint(fp, exec.FingerprintQuery(policy.ExecutionPolicy{}))

	inputs, err := json.Marshal([]model.PortRecord{
		{IP: "198.51.100.1", Port: 22, Proto: "tcp"},
		{IP: "198.51.100.1", Port: 53, Proto: "udp"}, // non-TCP records skipped
		{IP: "198.51.100.2", Port: 0},                // invalid
	})
	require.NoError(t, err)
	job := &model.Job{
		Capability: "service_fingerprint", InputKind: "port_records", Inputs: inputs,
		Policy: json.RawMessage(`{"proxy_url":"socks5://127.0.0.1:1080"}`),
	}
	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, store, "service_fingerprint")))

	require.Equal(t, []string{"198.51.100.1:22"}, fp.q.Targets, "only the tcp record is fingerprinted")
	require.Equal(t, "socks5://127.0.0.1:1080", fp.q.Proxy, "proxy rides the job snapshot")

	svc, err := store.GetAsset(context.Background(), asset.ID("p1", asset.TypeService, "198.51.100.1/22/ssh"))
	require.NoError(t, err)
	require.Equal(t, "OpenSSH_9.0", svc.Attrs["version"])
	require.Equal(t, "service_fingerprint", svc.Source)

	obs, err := store.ListObservations(context.Background(), model.ObservationQuery{ScanID: "s1"})
	require.NoError(t, err)
	require.Len(t, obs, 1)
}

// TestFingerprintExecutorGuard: the scan-side egress guard drops denied
// targets; a fully-denied batch is a no-op success.
func TestFingerprintExecutorGuard(t *testing.T) {
	fp := &captureFingerprinter{NoResult: true}
	e := exec.Fingerprint(fp, exec.FingerprintQuery(policy.ExecutionPolicy{}))
	inputs, err := json.Marshal([]model.PortRecord{{IP: "127.0.0.1", Port: 22, Proto: "tcp"}})
	require.NoError(t, err)
	job := &model.Job{
		Capability: "service_fingerprint", InputKind: "port_records", Inputs: inputs,
		// deny_private with no allows: loopback is out.
		Policy: json.RawMessage(`{"enforcement":{"egress":{"deny_private":true,"allow_cidrs":[],"deny_cidrs":[]}}}`),
	}
	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, storagetest.Open(t), "service_fingerprint")))
	require.Empty(t, fp.q.Targets, "loopback target denied by egress guard")
}
