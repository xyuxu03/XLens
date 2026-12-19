package scan_test

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
)

// fakeReadStore implements just the storage surface the read-chain methods
// touch. Both embedded interfaces are nil; the promoted methods exist only to
// satisfy contract.EmitStore/asset.QueryStore at compile time, and any
// unexpected call panics (loudly) instead of silently returning zero values.
type fakeReadStore struct {
	contract.EmitStore
	asset.QueryStore

	scans        map[string]*model.Scan
	targetSets   map[string]*model.TargetSet
	previews     map[string][]string
	stages       map[string][]*model.Stage
	observations []*model.Observation
	events       []*model.ScanEvent
	assets       []*asset.Asset
}

func newFakeReadStore() *fakeReadStore {
	return &fakeReadStore{
		scans:      map[string]*model.Scan{},
		targetSets: map[string]*model.TargetSet{},
		previews:   map[string][]string{},
		stages:     map[string][]*model.Stage{},
	}
}

func (f *fakeReadStore) GetScan(_ context.Context, id string) (*model.Scan, error) {
	sc, ok := f.scans[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return sc, nil
}

// ListScans returns the fake scans in the stable (created_at DESC, seq DESC)
// order the SQL uses, applying the query's paging bounds.
func (f *fakeReadStore) ListScans(_ context.Context, q model.ScanQuery) ([]*model.Scan, error) {
	var out []*model.Scan
	for _, sc := range f.scans {
		out = append(out, sc)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].Seq > out[j].Seq
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if q.Offset > 0 && q.Offset < len(out) {
		out = out[q.Offset:]
	} else if q.Offset >= len(out) {
		out = nil
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (f *fakeReadStore) GetScanBySeq(_ context.Context, seq int) (*model.Scan, error) {
	for _, sc := range f.scans {
		if sc.Seq == seq {
			return sc, nil
		}
	}
	return nil, model.ErrNotFound
}

func (f *fakeReadStore) ListStageSummaries(_ context.Context, scanID string) ([]*model.Stage, error) {
	// Mirror the summary projection: policy_snapshot is not selected.
	src := f.stages[scanID]
	out := make([]*model.Stage, 0, len(src))
	for _, st := range src {
		if st == nil {
			continue
		}
		c := *st
		c.Policy = nil
		out = append(out, &c)
	}
	return out, nil
}

func (f *fakeReadStore) ListStages(_ context.Context, scanID string) ([]*model.Stage, error) {
	return f.stages[scanID], nil
}

func (f *fakeReadStore) GetTargetSet(_ context.Context, id string) (*model.TargetSet, error) {
	set, ok := f.targetSets[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return set, nil
}

func (f *fakeReadStore) GetTargetSetsByIDs(_ context.Context, ids []string) ([]*model.TargetSet, error) {
	var out []*model.TargetSet
	for _, id := range ids {
		if set, ok := f.targetSets[id]; ok {
			out = append(out, set)
		}
	}
	return out, nil
}

func (f *fakeReadStore) ListTargetValuesBySet(_ context.Context, setIDs []string, limit int) (map[string][]string, error) {
	out := map[string][]string{}
	for _, id := range setIDs {
		values := f.previews[id]
		if limit > 0 && len(values) > limit {
			values = values[:limit]
		}
		out[id] = append([]string(nil), values...)
	}
	return out, nil
}

func (f *fakeReadStore) ListTargets(_ context.Context, setID string, fromSeq int64, limit int) ([]*model.Target, error) {
	var out []*model.Target
	for i, v := range f.previews[setID] {
		seq := i + 1
		if int64(seq) <= fromSeq {
			continue
		}
		if limit > 0 && len(out) >= limit {
			break
		}
		out = append(out, &model.Target{TargetSetID: setID, Seq: seq, Value: v})
	}
	return out, nil
}

func (f *fakeReadStore) ListObservations(_ context.Context, q model.ObservationQuery) ([]*model.Observation, error) {
	var out []*model.Observation
	for _, o := range f.observations {
		if q.ScanID != "" && o.ScanID != q.ScanID {
			continue
		}
		if q.SubjectType != "" && string(o.SubjectType) != q.SubjectType {
			continue
		}
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ObservedAt.Equal(out[j].ObservedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].ObservedAt.After(out[j].ObservedAt)
	})
	if q.Offset > 0 && q.Offset < len(out) {
		out = out[q.Offset:]
	} else if q.Offset >= len(out) {
		out = nil
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (f *fakeReadStore) CountObservations(_ context.Context, q model.ObservationQuery) (int, error) {
	n := 0
	for _, o := range f.observations {
		if q.ScanID != "" && o.ScanID != q.ScanID {
			continue
		}
		if q.SubjectType != "" && string(o.SubjectType) != q.SubjectType {
			continue
		}
		n++
	}
	return n, nil
}

// ListEventWindow reproduces the database selection: filter by scan/seq, read
// newest-first for before/default and oldest-first for after, LIMIT only.
func (f *fakeReadStore) ListEventWindow(_ context.Context, scanID string, before, after int64, limit int) ([]*model.ScanEvent, error) {
	var out []*model.ScanEvent
	for _, ev := range f.events {
		if ev.ScanID != scanID {
			continue
		}
		if before > 0 && ev.Seq >= before {
			continue
		}
		if after > 0 && ev.Seq <= after {
			continue
		}
		out = append(out, ev)
	}
	desc := after <= 0
	sort.Slice(out, func(i, j int) bool {
		if desc {
			return out[i].Seq > out[j].Seq
		}
		return out[i].Seq < out[j].Seq
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeReadStore) HasEventBefore(_ context.Context, scanID string, boundary int64) (bool, error) {
	for _, ev := range f.events {
		if ev.ScanID == scanID && ev.Seq < boundary {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeReadStore) HasEventAfter(_ context.Context, scanID string, boundary int64) (bool, error) {
	for _, ev := range f.events {
		if ev.ScanID == scanID && ev.Seq > boundary {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeReadStore) ListAssets(_ context.Context, q asset.AssetQuery) ([]*asset.Asset, error) {
	var out []*asset.Asset
	for _, a := range f.assets {
		if q.ProjectID != "" && a.ProjectID != q.ProjectID {
			continue
		}
		if len(q.Types) > 0 {
			ok := false
			for _, t := range q.Types {
				if a.Type == t {
					ok = true
					break
				}
			}
			if !ok {
				continue
			}
		}
		if q.Since != nil && a.FirstSeen.Before(*q.Since) {
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	if q.Offset > 0 && q.Offset < len(out) {
		out = out[q.Offset:]
	} else if q.Offset >= len(out) {
		out = nil
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (f *fakeReadStore) CountAssets(_ context.Context, q asset.AssetQuery) (int, error) {
	list, err := f.ListAssets(context.Background(), q)
	return len(list), err
}

func (f *fakeReadStore) CountAssetsByTypeQuery(_ context.Context, q asset.AssetQuery) (map[asset.Type]int, error) {
	out := map[asset.Type]int{}
	for _, a := range f.assets {
		if q.ProjectID != "" && a.ProjectID != q.ProjectID {
			continue
		}
		if q.Since != nil && a.FirstSeen.Before(*q.Since) {
			continue
		}
		out[a.Type]++
	}
	return out, nil
}

func newFakeService(f *fakeReadStore) *scan.ScanService {
	return scan.NewScanService(f, nil, f, nil, nil, nil, servicetest.QuietLog())
}

func TestAllowedScanActions(t *testing.T) {
	viewer := scan.AllowedScanActions(model.ScanRunning, true)
	require.Contains(t, viewer, "view")
	require.NotContains(t, viewer, "cancel", "viewers never receive a mutating action")

	require.Contains(t, scan.AllowedScanActions(model.ScanRunning, false), "cancel")
	require.Contains(t, scan.AllowedScanActions(model.ScanPaused, false), "resume")
	failed := scan.AllowedScanActions(model.ScanFailed, false)
	require.Contains(t, failed, "retry")
	require.NotContains(t, scan.AllowedScanActions(model.ScanFailed, false), "resume")
	require.Contains(t, scan.AllowedScanActions(model.ScanCompleted, false), "delete")
	unknown := scan.AllowedScanActions(model.ScanStatus("bogus"), false)
	require.Equal(t, []string{"view", "report", "results", "diff", "events"}, unknown)
}

func TestListCompactUsesTargetCountAndBoundedPreview(t *testing.T) {
	f := newFakeReadStore()
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.scans["scan_1"] = &model.Scan{
		ID: "scan_1", Seq: 1, ProjectID: "p1", TargetSetID: "ts1",
		Pipeline: "subdomain", Status: model.ScanRunning, CreatedAt: created,
	}
	f.targetSets["ts1"] = &model.TargetSet{ID: "ts1", Name: "501 targets", Count: 501}
	f.previews["ts1"] = []string{"a", "b", "c", "d", "e"}
	svc := newFakeService(f)

	items, err := svc.ListCompact(context.Background(), model.ScanQuery{})
	require.NoError(t, err)
	require.Len(t, items, 1)
	item := items[0]
	require.Equal(t, "501 targets", item.Name)
	require.Equal(t, 501, item.TargetCount, "compact list uses the target_set count, not the fetched page")
	require.Equal(t, []string{"a", "b", "c"}, item.TargetPreview, "preview is capped at three values")
	require.Equal(t, model.ScanRunning, item.Status)
}

func TestGetSummaryOmitsPolicyAndReportsTargetTotal(t *testing.T) {
	f := newFakeReadStore()
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.scans["scan_1"] = &model.Scan{
		ID: "scan_1", Seq: 1, ProjectID: "p1", TargetSetID: "ts1",
		Pipeline: "subdomain", Status: model.ScanRunning, CreatedAt: created,
		Policy: []byte(`{"secret":"SENTINEL"}`),
	}
	f.targetSets["ts1"] = &model.TargetSet{ID: "ts1", Name: "one", Count: 501}
	f.previews["ts1"] = []string{"a", "b", "c", "d"}
	f.stages["scan_1"] = []*model.Stage{{ID: "st1", ScanID: "scan_1", Name: "resolve", Capability: "resolve", Policy: []byte(`{"x":1}`)}}
	svc := newFakeService(f)

	sum, err := svc.GetSummary(context.Background(), "scan_1")
	require.NoError(t, err)
	require.Equal(t, 501, sum.TargetCount)
	require.Equal(t, []string{"a", "b", "c"}, sum.TargetPreview)
	require.Equal(t, "one", sum.Scan.Name)
	// The summary header type has no policy field; the stage summary keeps the
	// policy nil (the projection never selects it).
	require.Nil(t, sum.Stages[0].Policy)
	require.NotContains(t, mustJSONString(t, sum), "SENTINEL")
}

func mustJSONString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

func TestEventWindowNewestPageAndBoundaries(t *testing.T) {
	f := newFakeReadStore()
	f.scans["scan_1"] = &model.Scan{ID: "scan_1", Seq: 1, CreatedAt: time.Now()}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := int64(1); i <= 5; i++ {
		f.events = append(f.events, &model.ScanEvent{
			Seq: 9000 + i, ScanID: "scan_1", Type: "progress", CreatedAt: base.Add(time.Duration(i) * time.Second),
		})
	}
	// Another scan's events must never influence the boundaries.
	f.events = append(f.events, &model.ScanEvent{Seq: 10000, ScanID: "scan_2", Type: "progress"})
	svc := newFakeService(f)

	w, err := svc.EventWindow(context.Background(), "scan_1", 0, 0, 2)
	require.NoError(t, err)
	require.Len(t, w.Items, 2)
	require.Equal(t, "9004", w.Items[0].Seq)
	require.Equal(t, "9005", w.Items[1].Seq, "newest page is returned oldest-to-newest")
	require.Equal(t, "9004", w.OldestSeq)
	require.Equal(t, "9005", w.NewestSeq)
	require.True(t, w.HasOlder)
	require.False(t, w.HasNewer)

	// before: exclusive backwards cursor.
	back, err := svc.EventWindow(context.Background(), "scan_1", 9004, 0, 2)
	require.NoError(t, err)
	require.Len(t, back.Items, 2)
	require.Equal(t, "9002", back.Items[0].Seq)
	require.Equal(t, "9003", back.Items[1].Seq)
	require.True(t, back.HasOlder)
	require.True(t, back.HasNewer)

	// after: exclusive forward cursor, already oldest-first.
	fwd, err := svc.EventWindow(context.Background(), "scan_1", 0, 9003, 2)
	require.NoError(t, err)
	require.Len(t, fwd.Items, 2)
	require.Equal(t, "9004", fwd.Items[0].Seq)
	require.Equal(t, "9005", fwd.Items[1].Seq)
	require.True(t, fwd.HasOlder)
	require.False(t, fwd.HasNewer)
}

func TestEventWindowEmptyPage(t *testing.T) {
	f := newFakeReadStore()
	f.scans["scan_1"] = &model.Scan{ID: "scan_1"}
	svc := newFakeService(f)

	w, err := svc.EventWindow(context.Background(), "scan_1", 0, 0, 300)
	require.NoError(t, err)
	require.NotNil(t, w.Items)
	require.Empty(t, w.Items)
	require.Equal(t, "", w.OldestSeq)
	require.Equal(t, "", w.NewestSeq)
	require.False(t, w.HasOlder)
	require.False(t, w.HasNewer)
}

func TestEventWindowRejectsBothCursors(t *testing.T) {
	f := newFakeReadStore()
	f.scans["scan_1"] = &model.Scan{ID: "scan_1"}
	svc := newFakeService(f)

	_, err := svc.EventWindow(context.Background(), "scan_1", 10, 5, 10)
	require.Error(t, err)
	require.Contains(t, err.Error(), "mutually exclusive")
}

func TestObservationsTimelineOrderAndTotal(t *testing.T) {
	f := newFakeReadStore()
	f.scans["scan_1"] = &model.Scan{ID: "scan_1"}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.observations = []*model.Observation{
		{ID: "o1", ScanID: "scan_1", SubjectType: asset.TypeSubdomain, SubjectValue: "a", ObservedAt: base},
		{ID: "o2", ScanID: "scan_1", SubjectType: asset.TypeSecret, SubjectValue: "s", ObservedAt: base.Add(time.Minute)},
		{ID: "o3", ScanID: "scan_1", SubjectType: asset.TypeSecret, SubjectValue: "t", ObservedAt: base.Add(time.Minute)},
	}
	svc := newFakeService(f)

	list, err := svc.Observations(context.Background(), "scan_1", "", 2, 0, true)
	require.NoError(t, err)
	require.Equal(t, 3, list.Total, "total is the aggregate count for the filter")
	require.Len(t, list.Items, 2)
	require.Equal(t, "o3", list.Items[0].ID, "observed_at DESC, id DESC")
	require.Equal(t, "o2", list.Items[1].ID)

	secrets, err := svc.Observations(context.Background(), "scan_1", "secret", 10, 0, true)
	require.NoError(t, err)
	require.Equal(t, 2, secrets.Total)
	require.Len(t, secrets.Items, 2)

	_, err = svc.Observations(context.Background(), "scan_1", "bogus-type", 10, 0, false)
	require.Error(t, err)
}

func TestDiffPageAggregatesFullScopeWithPageDetail(t *testing.T) {
	f := newFakeReadStore()
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.scans["scan_1"] = &model.Scan{ID: "scan_1", ProjectID: "p1", CreatedAt: created}
	f.assets = []*asset.Asset{
		{ID: "a1", ProjectID: "p1", Type: asset.TypeSubdomain, Value: "a.example.com", FirstSeen: created.Add(time.Minute)},
		{ID: "a2", ProjectID: "p1", Type: asset.TypeSubdomain, Value: "b.example.com", FirstSeen: created.Add(time.Minute)},
		{ID: "a3", ProjectID: "p1", Type: asset.TypeIP, Value: "203.0.113.9", FirstSeen: created.Add(time.Minute)},
		{ID: "a4", ProjectID: "p1", Type: asset.TypeIP, Value: "old", FirstSeen: created.Add(-time.Hour)},
	}
	svc := newFakeService(f)

	page, err := svc.DiffPage(context.Background(), "scan_1", "subdomain", 1, 0)
	require.NoError(t, err)
	require.Equal(t, 2, page.Total, "total is the count for the requested type")
	require.Equal(t, 3, page.ScopeTotal, "scope_total covers every new asset type")
	require.Equal(t, map[string]int{"subdomain": 2, "ip": 1}, page.ByType)
	require.Len(t, page.Assets, 1)
	require.Equal(t, 1, page.Included)
	require.True(t, page.HasMore)
	require.True(t, page.Truncated)

	next, err := svc.DiffPage(context.Background(), "scan_1", "subdomain", 1, 1)
	require.NoError(t, err)
	require.Len(t, next.Assets, 1)
	require.False(t, next.HasMore)
}

// TestReportRangeMetadataAndViewerMasking pins the report's per-section scope
// metadata: the aggregate totals cover the whole scan while the detail slices
// are bounded and flagged as truncated, and viewer masking is applied to the
// single report object before any format is rendered.
type failingReportStore struct {
	*fakeReadStore
	failObservations bool
	failTargetSet    bool
}

func (f *failingReportStore) CountObservations(ctx context.Context, q model.ObservationQuery) (int, error) {
	if f.failObservations {
		return 0, errors.New("count unavailable")
	}
	return f.fakeReadStore.CountObservations(ctx, q)
}

func (f *failingReportStore) GetTargetSet(ctx context.Context, id string) (*model.TargetSet, error) {
	if f.failTargetSet {
		return nil, errors.New("target set unavailable")
	}
	return f.fakeReadStore.GetTargetSet(ctx, id)
}

func TestReportMarksUnavailableCountsInsteadOfSilentFallback(t *testing.T) {
	f := newFakeReadStore()
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f.scans["scan_1"] = &model.Scan{
		ID: "scan_1", Seq: 1, ProjectID: "p1", TargetSetID: "ts1",
		Pipeline: "subdomain", Status: model.ScanCompleted, CreatedAt: created,
	}
	f.targetSets["ts1"] = &model.TargetSet{ID: "ts1", Name: "many", Count: 50}
	f.previews["ts1"] = []string{"t1"}
	now := created.Add(time.Minute)
	f.observations = []*model.Observation{
		{ID: "o1", ScanID: "scan_1", SubjectType: asset.TypeSubdomain, SubjectValue: "www.example.com", State: "new", ObservedAt: now},
	}
	store := &failingReportStore{fakeReadStore: f, failObservations: true, failTargetSet: true}
	svc := scan.NewScanService(store, nil, store, nil, nil, nil, servicetest.QuietLog()).
		WithClock(func() time.Time { return now })

	rep, err := svc.Report(context.Background(), "scan_1", "json")
	require.NoError(t, err)
	var parsed scan.ScanReport
	require.NoError(t, json.Unmarshal(rep.Body, &parsed))
	require.False(t, parsed.ObservationsTotalAvailable)
	require.False(t, parsed.TargetsTotalAvailable)
	require.False(t, parsed.ObservationsTruncated)
	require.False(t, parsed.TargetsTruncated)
	require.Equal(t, 1, parsed.ObservationsTotal, "unavailable total must not be presented as authoritative")
	require.Equal(t, 1, parsed.TargetsTotal, "unavailable total must not be presented as authoritative")

	md, err := svc.Report(context.Background(), "scan_1", "md")
	require.NoError(t, err)
	require.Contains(t, string(md.Body), "总数暂不可用")
}

func TestReportRangeMetadataAndViewerMasking(t *testing.T) {
	f := newFakeReadStore()
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	finished := created.Add(10 * time.Minute)
	f.scans["scan_1"] = &model.Scan{
		ID: "scan_1", Seq: 1, ProjectID: "p1", TargetSetID: "ts1",
		Pipeline: "subdomain", Status: model.ScanCompleted, CreatedAt: created, FinishedAt: &finished,
	}
	f.targetSets["ts1"] = &model.TargetSet{ID: "ts1", Name: "five", Count: 5}
	f.previews["ts1"] = []string{"t1", "t2", "t3", "t4", "t5"}
	now := created.Add(time.Minute)
	const secret = "AKID1234567890abcd"
	f.assets = []*asset.Asset{
		{ID: "a1", ProjectID: "p1", Type: asset.TypeSubdomain, Value: "www.example.com", FirstSeen: now, LastSeen: now},
		{ID: "a2", ProjectID: "p1", Type: asset.TypeSecret, Value: secret, Attrs: map[string]any{"context": "k=" + secret}, FirstSeen: now, LastSeen: now},
	}
	f.observations = []*model.Observation{
		{ID: "o1", ScanID: "scan_1", SubjectType: asset.TypeSubdomain, SubjectValue: "www.example.com", State: "new", ObservedAt: now},
		{ID: "o2", ScanID: "scan_1", SubjectType: asset.TypeSecret, SubjectValue: secret, State: "new", ObservedAt: now},
	}
	svc := newFakeService(f).WithClock(func() time.Time { return now })

	rep, err := svc.Report(context.Background(), "scan_1", "json", scan.WithSecretMasking())
	require.NoError(t, err)
	var parsed scan.ScanReport
	require.NoError(t, json.Unmarshal(rep.Body, &parsed))
	require.Equal(t, 2, parsed.AssetsTotal)
	require.Equal(t, 2, parsed.AssetsIncluded)
	require.False(t, parsed.AssetsTruncated)
	require.Equal(t, 2, parsed.ObservationsTotal)
	require.Equal(t, 2, parsed.ObservationsIncluded)
	require.False(t, parsed.ObservationsTruncated)
	require.Equal(t, 5, parsed.TargetsTotal)
	require.Equal(t, 5, parsed.TargetsIncluded)
	require.False(t, parsed.TargetsTruncated)
	require.False(t, parsed.ScanActive)
	require.Equal(t, now, parsed.SnapshotAt)
	require.Equal(t, map[string]int{"subdomain": 1, "secret": 1}, parsed.AssetCounts)

	// Viewer masking is applied to the single report object: the secret never
	// appears in cleartext in any format.
	require.NotContains(t, string(rep.Body), secret)
	require.Contains(t, string(rep.Body), "AKID…‹masked›…cd")
	md, err := svc.Report(context.Background(), "scan_1", "md", scan.WithSecretMasking())
	require.NoError(t, err)
	require.NotContains(t, string(md.Body), secret)
	require.Contains(t, string(md.Body), "覆盖范围")

	htmlReport, err := svc.Report(context.Background(), "scan_1", "html", scan.WithSecretMasking())
	require.NoError(t, err)
	require.Contains(t, string(htmlReport.Body), "覆盖范围")
	require.NotContains(t, string(htmlReport.Body), secret)
	require.Contains(t, string(htmlReport.Body), "数据快照")
}
