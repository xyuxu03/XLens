package storage_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
)

// Each test gets a fresh SQLite file: no shared state, no DSN gating — the
// conformance suite always runs (embedded engine, ADR 0007).
func newStore(t *testing.T) (*storage.Store, context.Context) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	ctx := context.Background()
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return storage.NewStore(db), ctx
}

const testScopeCIDR = "10.0.0.0/8"

func TestProjectAssetRoundtrip(t *testing.T) {
	st, ctx := newStore(t)
	suffix := time.Now().UnixNano()
	pid := fmt.Sprintf("p-%d", suffix)
	now := time.Now().UTC().Truncate(time.Microsecond)

	require.NoError(t, st.CreateProject(ctx, &asset.Project{
		ID: pid, Name: fmt.Sprintf("it-%d", suffix),
		ScopeDomains: []string{"scanme.sh"}, ScopeCIDRs: []string{testScopeCIDR},
		EgressPolicy: map[string]any{"deny_private": true}, CreatedAt: now,
	}))
	p, err := st.GetProject(ctx, pid)
	require.NoError(t, err)
	require.Equal(t, true, p.EgressPolicy["deny_private"])

	sub := &asset.Asset{
		ID: asset.ID(pid, asset.TypeSubdomain, "www.scanme.sh"), ProjectID: pid,
		Type: asset.TypeSubdomain, Value: "www.scanme.sh",
		Attrs: map[string]any{"ip": "1.2.3.4"}, Tags: []string{"passive"},
		Source: "subfinder", SourceScanID: "s-1", FirstSeen: now, LastSeen: now,
	}
	require.NoError(t, st.UpsertAsset(ctx, sub))
	sub.Attrs = map[string]any{"status": "ok"}
	sub.SourceScanID = "s-2"
	require.NoError(t, st.UpsertAsset(ctx, sub))

	got, err := st.GetAsset(ctx, sub.ID)
	require.NoError(t, err)
	require.Equal(t, "subfinder", got.Source)
	require.Equal(t, "s-2", got.SourceScanID)
	require.Equal(t, "1.2.3.4", got.Attrs["ip"])
	require.Equal(t, "ok", got.Attrs["status"])

	ip := &asset.Asset{
		ID: asset.ID(pid, asset.TypeIP, "1.2.3.4"), ProjectID: pid,
		Type: asset.TypeIP, Value: "1.2.3.4", FirstSeen: now, LastSeen: now,
	}
	require.NoError(t, st.UpsertAsset(ctx, ip))
	require.NoError(t, st.UpsertEdge(ctx, &asset.Edge{
		ID:        asset.EdgeID(pid, sub.ID, ip.ID, asset.RelResolvesTo),
		ProjectID: pid, SrcID: sub.ID, DstID: ip.ID, Relation: asset.RelResolvesTo,
		FirstSeen: now, LastSeen: now,
	}))
	edges, neighbors, err := st.ListAssetEdges(ctx, sub.ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Len(t, neighbors, 2)

	_, err = st.GetAsset(ctx, "no-such")
	require.ErrorIs(t, err, model.ErrNotFound)
}

func TestScanStageTargetRoundtrip(t *testing.T) {
	st, ctx := newStore(t)
	suffix := time.Now().UnixNano()
	pid := fmt.Sprintf("p-%d", suffix)
	now := time.Now().UTC()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: pid, Name: fmt.Sprintf("it-%d", suffix), CreatedAt: now}))

	tsID := fmt.Sprintf("ts-%d", suffix)
	ts := &model.TargetSet{ID: tsID, ProjectID: pid, Name: "dns", Origin: "inline", Count: 2,
		ByType: map[string]int{"domain": 2}, CreatedAt: now}
	targets := []*model.Target{
		{ID: fmt.Sprintf("tg-%d-1", suffix), TargetSetID: tsID, Seq: 1, Type: model.TargetDomain, Value: "scanme.sh", State: model.TargetStatePending},
		{ID: fmt.Sprintf("tg-%d-2", suffix), TargetSetID: tsID, Seq: 2, Type: model.TargetDomain, Value: "example.com", State: model.TargetStatePending},
	}
	require.NoError(t, st.CreateTargetSet(ctx, ts, targets))
	gotTS, err := st.GetTargetSet(ctx, tsID)
	require.NoError(t, err)
	require.Equal(t, 2, gotTS.Count)
	require.Equal(t, 2, gotTS.ByType["domain"])

	list, err := st.ListTargets(ctx, tsID, 0, 10)
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, "scanme.sh", list[0].Value)

	require.NoError(t, st.UpdateTargetState(ctx, targets[0].ID, model.TargetStateDone))
	one, err := st.ListTargets(ctx, tsID, 1, 10)
	require.NoError(t, err)
	require.Len(t, one, 1)
	require.Equal(t, "example.com", one[0].Value)

	scanID := fmt.Sprintf("sc-%d", suffix)
	require.NoError(t, st.CreateScan(ctx, &model.Scan{
		ID: scanID, ProjectID: pid, TargetSetID: tsID, Pipeline: "dns", ExecutionMode: model.ExecutionRecipe,
		Policy: []byte(`{"name":"normal"}`), Status: model.ScanPending, CreatedAt: now,
	}))
	require.NoError(t, st.UpdateScanStatus(ctx, scanID, model.ScanRunning, ""))
	require.NoError(t, st.UpdateScanProgress(ctx, scanID, model.ScanProgress{TotalJobs: 2, Done: 1}))
	s, err := st.GetScan(ctx, scanID)
	require.NoError(t, err)
	require.Equal(t, model.ScanRunning, s.Status)
	require.Equal(t, model.ExecutionRecipe, s.ExecutionMode)
	require.NotNil(t, s.StartedAt)
	require.Equal(t, 1, s.Progress.Done)

	stageID := fmt.Sprintf("stg-%d", suffix)
	require.NoError(t, st.CreateStage(ctx, &model.Stage{
		ID: stageID, ScanID: scanID, Name: "dns", Capability: "dnsx", Ordinal: 7,
		Status: model.StagePending, Policy: []byte(`{}`), CreatedAt: now,
	}))
	require.NoError(t, st.UpdateStageStatus(ctx, stageID, model.StageRunning, ""))
	require.NoError(t, st.UpdateStageProgress(ctx, stageID, 2, 1, 0, 1))
	stg, err := st.GetStage(ctx, stageID)
	require.NoError(t, err)
	require.Equal(t, model.StageRunning, stg.Status)
	require.Equal(t, 7, stg.Ordinal)
	require.Equal(t, 1, stg.Findings)

	active, err := st.ListActiveScans(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(active), 1)
}

func TestStageFeedbackRoundtrip(t *testing.T) {
	st, ctx := newStore(t)
	suffix := time.Now().UnixNano()
	pid := fmt.Sprintf("p-%d", suffix)
	now := time.Now().UTC()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: pid, Name: fmt.Sprintf("it-%d", suffix), CreatedAt: now}))
	tsID := fmt.Sprintf("ts-%d", suffix)
	require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{ID: tsID, ProjectID: pid, Name: "x", Origin: "inline", Count: 0, CreatedAt: now}, nil))
	scanID := fmt.Sprintf("sc-%d", suffix)
	require.NoError(t, st.CreateScan(ctx, &model.Scan{ID: scanID, ProjectID: pid, TargetSetID: tsID, Pipeline: "full_recon", Status: model.ScanRunning, CreatedAt: now}))

	stageID := fmt.Sprintf("stg-%d", suffix)
	stage := &model.Stage{
		ID: stageID, ScanID: scanID, Name: "resolve", Capability: "resolve", Status: model.StagePending, CreatedAt: now,
		Deps:     []string{"subdomain"},
		Inputs:   []model.StageInput{{From: "subdomain", Convert: "subdomain_records_to_resolve_names"}, {From: "tls", Convert: "tls_records_to_resolve_names", Feedback: true}},
		Feedback: &model.StageFeedback{Enabled: true, MaxRounds: 2, Budget: 5000},
	}
	require.NoError(t, st.CreateStage(ctx, stage))

	// Roundtrip: feedback policy and marked feedback edge persist.
	got, err := st.GetStage(ctx, stageID)
	require.NoError(t, err)
	require.NotNil(t, got.Feedback)
	require.True(t, got.Feedback.Enabled)
	require.Equal(t, 2, got.Feedback.MaxRounds)
	require.Equal(t, 5000, got.Feedback.Budget)
	require.Len(t, got.Inputs, 2)
	require.False(t, got.Inputs[0].Feedback)
	require.True(t, got.Inputs[1].Feedback)

	// Feedback counters advance.
	require.NoError(t, st.UpdateStageFeedback(ctx, stageID, 1, 42))
	got, err = st.GetStage(ctx, stageID)
	require.NoError(t, err)
	require.Equal(t, 1, got.Round)
	require.Equal(t, 42, got.BudgetUsed)

	listed, err := st.ListStages(ctx, scanID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.NotNil(t, listed[0].Feedback)

	// Stages without feedback persist nil.
	plainID := fmt.Sprintf("stg-%d-plain", suffix)
	require.NoError(t, st.CreateStage(ctx, &model.Stage{
		ID: plainID, ScanID: scanID, Name: "tls", Capability: "tls_inspect", Status: model.StagePending, CreatedAt: now,
	}))
	plain, err := st.GetStage(ctx, plainID)
	require.NoError(t, err)
	require.Nil(t, plain.Feedback)
}

func TestJobQueueLeaseAndReaper(t *testing.T) {
	st, ctx := newStore(t)
	suffix := time.Now().UnixNano()
	pid := fmt.Sprintf("p-%d", suffix)
	now := time.Now().UTC()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: pid, Name: fmt.Sprintf("it-%d", suffix), CreatedAt: now}))
	tsID := fmt.Sprintf("ts-%d", suffix)
	require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{ID: tsID, ProjectID: pid, Name: "x", Origin: "inline", Count: 0, CreatedAt: now}, nil))
	scanID := fmt.Sprintf("sc-%d", suffix)
	require.NoError(t, st.CreateScan(ctx, &model.Scan{ID: scanID, ProjectID: pid, TargetSetID: tsID, Pipeline: "dns", Status: model.ScanPending, CreatedAt: now}))
	stageID := fmt.Sprintf("stg-%d", suffix)
	require.NoError(t, st.CreateStage(ctx, &model.Stage{ID: stageID, ScanID: scanID, Name: "dns", Capability: "dnsx", Status: model.StageRunning, CreatedAt: now}))

	j := &model.Job{
		ID: fmt.Sprintf("j-%d", suffix), ScanID: scanID, StageID: stageID, Capability: "dnsx",
		InputKind: "resolve_names", Inputs: []byte(`[{"name":"scanme.sh"}]`), DedupKey: "k1",
		Status: model.JobQueued, MaxAttempts: 3, CreatedAt: now,
	}
	created, err := st.EnqueueJob(ctx, j)
	require.NoError(t, err)
	require.True(t, created)

	dup := *j
	dup.ID = fmt.Sprintf("j-%d-dup", suffix)
	created, err = st.EnqueueJob(ctx, &dup)
	require.NoError(t, err)
	require.False(t, created, "duplicate dedup_key must not enqueue")

	leased, err := st.LeaseJob(ctx, "dnsx", "w1", time.Minute)
	require.NoError(t, err)
	require.Equal(t, j.ID, leased.ID)
	require.Equal(t, model.JobLeased, leased.Status)
	require.Equal(t, 1, leased.Attempt)
	require.Equal(t, "w1", leased.LeaseOwner)

	// No more queued jobs for this capability.
	_, err = st.LeaseJob(ctx, "dnsx", "w1", time.Minute)
	require.ErrorIs(t, err, model.ErrNotFound)

	// Heartbeat by the wrong owner loses the lease.
	require.ErrorIs(t, st.Heartbeat(ctx, j.ID, "w2", leased.LeaseToken, time.Minute), model.ErrLeaseLost)
	require.NoError(t, st.Heartbeat(ctx, j.ID, "w1", leased.LeaseToken, time.Minute))

	// Expired lease is requeued by the reaper.
	j2 := &model.Job{
		ID: fmt.Sprintf("j2-%d", suffix), ScanID: scanID, StageID: stageID, Capability: "dnsx",
		InputKind: "resolve_names", Inputs: []byte(`[{"name":"example.com"}]`), DedupKey: "k2",
		Status: model.JobQueued, MaxAttempts: 3, CreatedAt: now,
	}
	_, err = st.EnqueueJob(ctx, j2)
	require.NoError(t, err)
	expired, err := st.LeaseJob(ctx, "dnsx", "w1", -time.Second)
	require.NoError(t, err)
	require.Equal(t, j2.ID, expired.ID)
	n, err := st.RequeueExpired(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	released, err := st.GetJob(ctx, j2.ID)
	require.NoError(t, err)
	require.Equal(t, model.JobQueued, released.Status)

	// Fail with retry requeues; second lease then completes.
	released2, err := st.LeaseJob(ctx, "dnsx", "w1", time.Minute)
	require.NoError(t, err)
	require.NoError(t, st.FailJob(ctx, released2.ID, "w1", released2.LeaseToken, "boom", true))
	afterFail, err := st.GetJob(ctx, released2.ID)
	require.NoError(t, err)
	require.Equal(t, model.JobQueued, afterFail.Status)

	// Complete the first leased job.
	require.NoError(t, st.CompleteJob(ctx, j.ID, "w1", leased.LeaseToken))
	done, err := st.GetJob(ctx, j.ID)
	require.NoError(t, err)
	require.Equal(t, model.JobDone, done.Status)

	counts, err := st.CountJobsByStage(ctx, stageID)
	require.NoError(t, err)
	require.Equal(t, 2, counts.Total, "dedup-rejected job must not count")

	caps, err := st.ListQueuedCapabilities(ctx)
	require.NoError(t, err)
	require.Contains(t, caps, "dnsx")

	cancelled, err := st.CancelJobsByScan(ctx, scanID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, cancelled, 1)
}

func TestObservationEndpointEvent(t *testing.T) {
	st, ctx := newStore(t)
	suffix := time.Now().UnixNano()
	pid := fmt.Sprintf("p-%d", suffix)
	now := time.Now().UTC()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: pid, Name: fmt.Sprintf("it-%d", suffix), CreatedAt: now}))
	tsID := fmt.Sprintf("ts-%d", suffix)
	require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{ID: tsID, ProjectID: pid, Name: "x", Origin: "inline", CreatedAt: now}, nil))
	scanID := fmt.Sprintf("sc-%d", suffix)
	require.NoError(t, st.CreateScan(ctx, &model.Scan{ID: scanID, ProjectID: pid, TargetSetID: tsID, Pipeline: "dns", Status: model.ScanRunning, CreatedAt: now}))

	obs := &model.Observation{
		ID: fmt.Sprintf("o-%d-1", suffix), ScanID: scanID, StageID: "s1", Capability: "dnsx",
		SubjectType: asset.TypeSubdomain, SubjectValue: "www.scanme.sh", State: "alive",
		Attrs: map[string]any{"ip": "1.2.3.4"}, ObservedAt: now,
	}
	require.NoError(t, st.RecordObservation(ctx, obs))
	obs.ID = fmt.Sprintf("o-%d-2", suffix)
	obs.Attrs = map[string]any{"cdn": "cloudflare"}
	require.NoError(t, st.RecordObservation(ctx, obs))

	obsList, err := st.ListObservations(ctx, model.ObservationQuery{ScanID: scanID, SubjectType: string(asset.TypeSubdomain)})
	require.NoError(t, err)
	require.Len(t, obsList, 1, "observation dedup key must upsert")
	require.Equal(t, "cloudflare", obsList[0].Attrs["cdn"])
	require.Equal(t, "1.2.3.4", obsList[0].Attrs["ip"])

	ep := &model.Endpoint{
		ID: fmt.Sprintf("e-%d", suffix), ProjectID: pid, Method: "GET", URL: "https://scanme.sh/api/v1",
		Params: []model.Param{{Name: "q", In: "query"}}, ContentType: "application/json", StatusCode: 200,
		Source: "openapi", Confidence: "authoritative", FirstSeen: now, LastSeen: now,
	}
	require.NoError(t, st.UpsertEndpoint(ctx, ep))
	ep.StatusCode = 401
	require.NoError(t, st.UpsertEndpoint(ctx, ep))
	eps, err := st.ListEndpoints(ctx, model.EndpointQuery{ProjectID: pid})
	require.NoError(t, err)
	require.Len(t, eps, 1)
	require.Equal(t, 401, eps[0].StatusCode)
	require.Len(t, eps[0].Params, 1)

	// A later weak observation without params must not erase authoritative
	// evidence collected from OpenAPI or an earlier crawl.
	ep.Params = nil
	ep.ContentType = ""
	ep.Source = "response"
	ep.Confidence = "weak"
	require.NoError(t, st.UpsertEndpoint(ctx, ep))
	eps, err = st.ListEndpoints(ctx, model.EndpointQuery{ProjectID: pid})
	require.NoError(t, err)
	require.Len(t, eps[0].Params, 1)
	require.Equal(t, "q", eps[0].Params[0].Name)
	require.Equal(t, "authoritative", eps[0].Confidence)
	require.Equal(t, "openapi", eps[0].Source)
	require.Equal(t, "application/json", eps[0].ContentType)

	seq1, err := st.AppendEvent(ctx, &model.ScanEvent{ScanID: scanID, Type: "scan.started", CreatedAt: now})
	require.NoError(t, err)
	_, err = st.AppendEvent(ctx, &model.ScanEvent{ScanID: scanID, Type: "stage.started", Payload: map[string]any{"stage": "dns"}, CreatedAt: now})
	require.NoError(t, err)
	events, err := st.ListEvents(ctx, scanID, seq1, 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "stage.started", events[0].Type)
}

func TestEventRetention(t *testing.T) {
	st, ctx := newStore(t)
	suffix := time.Now().UnixNano()
	pid := fmt.Sprintf("p-%d", suffix)
	now := time.Now().UTC()
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: pid, Name: fmt.Sprintf("it-%d", suffix), CreatedAt: now}))
	tsID := fmt.Sprintf("ts-%d", suffix)
	require.NoError(t, st.CreateTargetSet(ctx, &model.TargetSet{ID: tsID, ProjectID: pid, Name: "x", Origin: "inline", CreatedAt: now}, nil))
	scanID := fmt.Sprintf("sc-%d", suffix)
	require.NoError(t, st.CreateScan(ctx, &model.Scan{ID: scanID, ProjectID: pid, TargetSetID: tsID, Pipeline: "dns", Status: model.ScanRunning, CreatedAt: now}))

	old := now.Add(-72 * time.Hour)
	_, err := st.AppendEvent(ctx, &model.ScanEvent{ScanID: scanID, Type: "scan.started", CreatedAt: old})
	require.NoError(t, err)
	_, err = st.AppendEvent(ctx, &model.ScanEvent{ScanID: scanID, Type: "stage.started", CreatedAt: now})
	require.NoError(t, err)

	n, err := st.PruneEvents(ctx, now.Add(-24*time.Hour))
	require.NoError(t, err)
	require.EqualValues(t, 1, n)

	events, err := st.ListEvents(ctx, scanID, 0, 10)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "stage.started", events[0].Type)

	// Idempotent: nothing older remains.
	n, err = st.PruneEvents(ctx, now.Add(-24*time.Hour))
	require.NoError(t, err)
	require.EqualValues(t, 0, n)
}

func TestUserRegisterAtomicRole(t *testing.T) {
	st, ctx := newStore(t)
	now := time.Now().UTC()

	// First registration becomes system_admin; all later self-registration is
	// rejected inside the same transaction (including concurrent requests).
	first := &user.User{ID: "usr-1", Username: "root", PasswordHash: "x", CreatedAt: now}
	require.NoError(t, st.RegisterUser(ctx, first))
	require.Equal(t, user.RoleSystemAdmin, first.Role)

	second := &user.User{ID: "usr-2", Username: "alice", PasswordHash: "x", CreatedAt: now}
	require.ErrorIs(t, st.RegisterUser(ctx, second), user.ErrRegistrationClosed)

	ok, err := st.HasSystemAdmin(ctx)
	require.NoError(t, err)
	require.True(t, ok)

	// Duplicate username rejected by administrative account creation too.
	dup := &user.User{ID: "usr-3", Username: "root", PasswordHash: "x", CreatedAt: now}
	require.ErrorIs(t, st.CreateUser(ctx, dup), user.ErrConflict)
}

// TestMCPTokenRoundtrip exercises the console-issued agent token store: only
// the hash is persisted, lookups resolve by hash and revocation removes it.
func TestMCPTokenRoundtrip(t *testing.T) {
	st, ctx := newStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)

	plain, hash, err := user.NewMCPToken()
	require.NoError(t, err)
	require.NotEmpty(t, plain)
	require.Equal(t, hash, user.HashMCPToken(plain))

	require.NoError(t, st.CreateMCPToken(ctx, "mcptok_1", "opencode", hash, now))

	got, err := st.ValidateMCPToken(ctx, hash)
	require.NoError(t, err)
	require.Equal(t, "opencode", got.Name)
	require.Nil(t, got.LastUsedAt)

	// Unknown hash → not found.
	_, err = st.ValidateMCPToken(ctx, user.HashMCPToken("xlens_nope"))
	require.ErrorIs(t, err, user.ErrMCPTokenNotFound)

	// Touch records last-used.
	used := now.Add(time.Minute)
	require.NoError(t, st.TouchMCPToken(ctx, hash, used))
	got, err = st.ValidateMCPToken(ctx, hash)
	require.NoError(t, err)
	require.NotNil(t, got.LastUsedAt)
	require.WithinDuration(t, used, *got.LastUsedAt, time.Second)

	list, err := st.ListMCPTokens(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)

	n, err := st.CountMCPTokens(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)

	require.NoError(t, st.DeleteMCPToken(ctx, "mcptok_1"))
	_, err = st.ValidateMCPToken(ctx, hash)
	require.ErrorIs(t, err, user.ErrMCPTokenNotFound)
	// Revoking again → not found.
	require.ErrorIs(t, st.DeleteMCPToken(ctx, "mcptok_1"), user.ErrMCPTokenNotFound)
}

// TestSettingsOverrideRoundtrip: the runtime settings KV layer (migration
// 0013) upserts, reads, and deletes overrides; a missing key reports set=false.
func TestSettingsOverrideRoundtrip(t *testing.T) {
	st, ctx := newStore(t)

	// missing key → not set
	_, set, err := st.GetSetting(ctx, "proxy.url")
	require.NoError(t, err)
	require.False(t, set)

	// set → readable
	require.NoError(t, st.SetSetting(ctx, "proxy.url", "socks5://127.0.0.1:1080"))
	v, set, err := st.GetSetting(ctx, "proxy.url")
	require.NoError(t, err)
	require.True(t, set)
	require.Equal(t, "socks5://127.0.0.1:1080", v)

	// upsert overwrites
	require.NoError(t, st.SetSetting(ctx, "proxy.url", "http://corp:7890"))
	v, _, err = st.GetSetting(ctx, "proxy.url")
	require.NoError(t, err)
	require.Equal(t, "http://corp:7890", v)

	// delete → falls back to not-set
	require.NoError(t, st.DeleteSetting(ctx, "proxy.url"))
	_, set, err = st.GetSetting(ctx, "proxy.url")
	require.NoError(t, err)
	require.False(t, set)

	// independent keys don't collide
	require.NoError(t, st.SetSetting(ctx, "a", "1"))
	require.NoError(t, st.SetSetting(ctx, "b", "2"))
	va, _, _ := st.GetSetting(ctx, "a")
	vb, _, _ := st.GetSetting(ctx, "b")
	require.Equal(t, "1", va)
	require.Equal(t, "2", vb)
}

// TestProxyPoolRoundtrip: the proxy pool table (migration 0014) CRUDs
// pool entries; name uniqueness is enforced at the service layer.
func TestProxyPoolRoundtrip(t *testing.T) {
	st, ctx := newStore(t)

	p := &model.Proxy{
		ID: "pxy_1", Name: "clash", URL: "socks5://127.0.0.1:7890",
		Scheme: "socks5", Enabled: true, Note: "local",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, st.CreateProxy(ctx, p))

	got, err := st.GetProxy(ctx, "pxy_1")
	require.NoError(t, err)
	require.Equal(t, "clash", got.Name)
	require.Equal(t, "socks5://127.0.0.1:7890", got.URL)
	require.True(t, got.Enabled)
	require.Equal(t, "local", got.Note)

	// update roundtrip
	got.Name, got.URL, got.Enabled = "clash-v2", "http://10.0.0.2:7890", false
	got.UpdatedAt = time.Now().UTC()
	require.NoError(t, st.UpdateProxy(ctx, got))
	got, err = st.GetProxy(ctx, "pxy_1")
	require.NoError(t, err)
	require.Equal(t, "clash-v2", got.Name)
	require.False(t, got.Enabled)

	// list
	p2 := &model.Proxy{ID: "pxy_2", Name: "aaa", URL: "http://x:1", Scheme: "http", Enabled: true, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	require.NoError(t, st.CreateProxy(ctx, p2))
	list, err := st.ListProxies(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, "aaa", list[0].Name, "ordered by name")

	// delete + not-found paths
	require.NoError(t, st.DeleteProxy(ctx, "pxy_1"))
	_, err = st.GetProxy(ctx, "pxy_1")
	require.ErrorIs(t, err, model.ErrNotFound)
	require.ErrorIs(t, st.DeleteProxy(ctx, "pxy_1"), model.ErrNotFound)
}
