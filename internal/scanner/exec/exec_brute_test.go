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

// fakeBruter records the query it received and emits canned hits. Configured
// mirrors the adapter's dictionary gate.
type fakeBruter struct {
	users   []string
	pass    []string
	got     capability.BruteQuery
	results []capability.BruteResult
	calls   int
	loadErr error
}

func (f *fakeBruter) Configured() bool { return len(f.users) > 0 && len(f.pass) > 0 }

func (f *fakeBruter) Brute(_ context.Context, q capability.BruteQuery, emit func(capability.BruteResult) error) error {
	f.calls++
	f.got = q
	for _, r := range f.results {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func bruteJob(policySnapshot json.RawMessage, targets ...model.BruteTarget) *model.Job {
	raw, err := json.Marshal(targets)
	if err != nil {
		panic(err)
	}
	return &model.Job{
		ScanID:     "s1",
		StageID:    "st-s1",
		Capability: "brute",
		InputKind:  "brute_targets",
		Inputs:     raw,
		Policy:     policySnapshot,
	}
}

func brutePolicySnapshot(enabled bool) json.RawMessage {
	// The stage snapshot's capability object IS the BruteforceOptions JSON
	// (policy.CapabilitySnapshot("brute") marshals p.Capability.Bruteforce
	// directly, no wrapper key).
	raw, err := json.Marshal(map[string]any{
		"capability": map[string]any{"enabled": enabled},
	})
	if err != nil {
		panic(err)
	}
	return raw
}

func TestBruteExecutorSkipsWhenPolicyNotEnabled(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	b := &fakeBruter{users: []string{"root"}, pass: []string{"admin"}}
	e := exec.Brute(b, exec.BruteQuery(policy.ExecutionPolicy{}, policy.BruteforceOptions{}))

	// Per-scan snapshot without enabled=true: the stage is skipped, the
	// bruter never runs.
	require.NoError(t, e.Execute(context.Background(), bruteJob(brutePolicySnapshot(false),
		model.BruteTarget{Host: "203.0.113.10", Port: 22, Service: "ssh"}), mergerEmit(t, store, "brute")))
	require.Equal(t, 0, b.calls)

	assets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Empty(t, assets)
}

func TestBruteExecutorSkipsWhenDictionaryEmpty(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	b := &fakeBruter{users: nil, pass: nil} // dictionary empty → Configured false
	e := exec.Brute(b, exec.BruteQuery(policy.ExecutionPolicy{}, policy.BruteforceOptions{}))

	require.NoError(t, e.Execute(context.Background(), bruteJob(brutePolicySnapshot(true),
		model.BruteTarget{Host: "203.0.113.10", Port: 22, Service: "ssh"}), mergerEmit(t, store, "brute")))
	require.Equal(t, 0, b.calls)
}

func TestBruteExecutorRunsAndEmitsFindings(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	b := &fakeBruter{
		users: []string{"root"},
		pass:  []string{"admin"},
		results: []capability.BruteResult{{
			Host: "203.0.113.10", Port: 22, Service: "ssh",
			Username: "root", Password: "s3cret-password", Banner: "SSH-2.0-OpenSSH",
		}},
	}
	e := exec.Brute(b, exec.BruteQuery(policy.ExecutionPolicy{}, policy.BruteforceOptions{})).WithOutputs(store)

	job := bruteJob(brutePolicySnapshot(true),
		model.BruteTarget{Host: "203.0.113.10", Port: 22, Service: "ssh"},
		// out of enforcement scope (default egress denies nothing here, but
		// this target exercises the guard pass-through)
		model.BruteTarget{Host: "198.51.100.7", Port: 3306, Service: "mysql"},
	)
	require.NoError(t, e.Execute(context.Background(), job, mergerEmit(t, store, "brute")))
	require.Equal(t, 1, b.calls)
	require.Len(t, b.got.Targets, 2)
	require.Equal(t, 22, b.got.Targets[0].Port)
	require.Equal(t, "ssh", b.got.Targets[0].Service)

	// The hit reduces to a credential (secret) finding keyed by the password.
	secrets, err := store.ListAssets(context.Background(), asset.AssetQuery{ProjectID: "p1", Types: []asset.Type{asset.TypeSecret}})
	require.NoError(t, err)
	require.Len(t, secrets, 1)
	require.Equal(t, "s3cret-password", secrets[0].Value)
	require.Equal(t, "brute", secrets[0].Source)
	require.Equal(t, "weak_password", secrets[0].Attrs["kind"])
	require.Equal(t, "root", secrets[0].Attrs["username"])
	// PG jsonb numbers decode as float64.
	require.EqualValues(t, 22, secrets[0].Attrs["port"])
}

func TestBruteExecutorTerminalNoStageRecords(t *testing.T) {
	// The brute capability is terminal: toRecords returns nil (no stage
	// output records), so a wired WithOutputs store receives nothing.
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	b := &fakeBruter{users: []string{"root"}, pass: []string{"admin"}}
	e := exec.Brute(b, exec.BruteQuery(policy.ExecutionPolicy{}, policy.BruteforceOptions{})).WithOutputs(store)

	require.NoError(t, e.Execute(context.Background(), bruteJob(brutePolicySnapshot(true),
		model.BruteTarget{Host: "203.0.113.10", Port: 22, Service: "ssh"}), mergerEmit(t, store, "brute")))
	outs, err := store.ListStageOutputs(context.Background(), "st-s1", 0, 10)
	require.NoError(t, err)
	require.Empty(t, outs, "brute is a terminal consumer: no stage records")
}

func TestBruteQueryBuilderDisabledYieldsEmptyQuery(t *testing.T) {
	require.Equal(t, capability.BruteQuery{}, exec.BruteQuery(policy.ExecutionPolicy{Concurrency: 5, Timeout: 1}, policy.BruteforceOptions{}))
	q := exec.BruteQuery(policy.ExecutionPolicy{Concurrency: 5, Timeout: 1}, policy.BruteforceOptions{Enabled: true})
	require.Equal(t, 5, q.Threads)
	require.NotZero(t, q.Timeout)
}
