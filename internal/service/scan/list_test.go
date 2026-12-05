package scan_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// listReadCounter wraps the PostgreSQL store and counts the single-set
// GetTargetSet reads. ScanService.Get must decorate through them, while the
// batched ScanService.List must not pay one read per scan — the counter
// distinguishes the two paths.
type listReadCounter struct {
	*storage.Store
	getTargetSets int
}

func (c *listReadCounter) GetTargetSet(ctx context.Context, id string) (*model.TargetSet, error) {
	c.getTargetSets++
	return c.Store.GetTargetSet(ctx, id)
}

// seedScanWithTargets writes one scan + target set with n targets (seq 1..n).
func seedScanWithTargets(t *testing.T, store *storage.Store, projectID, setID, scanID, name string, n int, created time.Time) []string {
	t.Helper()
	ctx := context.Background()
	rows := make([]*model.Target, n)
	want := make([]string, n)
	for i := range rows {
		value := fmt.Sprintf("t%04d.example.com", i+1)
		rows[i] = &model.Target{
			ID: fmt.Sprintf("%s-%d", setID, i+1), TargetSetID: setID, Seq: i + 1,
			Type: model.TargetDomain, Value: value, State: model.TargetStatePending,
		}
		want[i] = value
	}
	require.NoError(t, store.CreateScanAggregate(ctx,
		&model.TargetSet{
			ID: setID, ProjectID: projectID, Name: name, Origin: "inline",
			Count: n, ByType: map[string]int{"domain": n}, CreatedAt: created,
		},
		rows,
		&model.Scan{ID: scanID, ProjectID: projectID, TargetSetID: setID, Pipeline: "dns", Status: model.ScanCompleted, CreatedAt: created},
		nil,
	))
	return want
}

// TestScanListBatchedDecorationMatchesSingleScan pins the list N+1 fix: the
// page decoration is fetched in bounded batched reads and must produce
// exactly the name/target values the per-scan (Get) decoration produces —
// including the 1000-target truncation and the empty-set case.
func TestScanListBatchedDecorationMatchesSingleScan(t *testing.T) {
	ctx := context.Background()
	st := storagetest.Open(t)
	require.NoError(t, st.CreateProject(ctx, &asset.Project{ID: "proj_list", Name: "list", CreatedAt: time.Now()}))

	base := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
	singles := seedScanWithTargets(t, st, "proj_list", "ts-one", "scan_one", "one target", 1, base)
	_ = seedScanWithTargets(t, st, "proj_list", "ts-empty", "scan_empty", "no targets", 0, base.Add(time.Minute))
	many := seedScanWithTargets(t, st, "proj_list", "ts-many", "scan_many", "many targets", 1005, base.Add(2*time.Minute))

	counter := &listReadCounter{Store: st}
	svc := scan.NewScanService(counter, counter, counter, planner.New(nil),
		scheduler.New(counter, queue.New(counter), scheduler.Config{}, servicetest.QuietLog()), nil, servicetest.QuietLog())

	items, err := svc.List(ctx, model.ScanQuery{ProjectID: "proj_list"})
	require.NoError(t, err)
	require.Len(t, items, 3)
	require.Zero(t, counter.getTargetSets, "the scan list must batch its decoration, not read target sets per scan")

	bySet := map[string]*model.Scan{}
	for _, listed := range items {
		bySet[listed.TargetSetID] = listed
	}

	// The batched page decoration is byte-identical to the per-scan one.
	for _, listed := range items {
		detail, err := svc.Get(ctx, listed.ID)
		require.NoError(t, err)
		require.Equal(t, detail.Name, listed.Name, "batched name for %s", listed.TargetSetID)
		require.Equal(t, detail.Targets, listed.Targets, "batched targets for %s", listed.TargetSetID)
	}
	require.Equal(t, 3, counter.getTargetSets, "single-scan Get keeps its per-scan decoration")

	// Truncation at the 1000-target list limit, in seq order.
	require.Len(t, bySet["ts-many"].Targets, 1000)
	require.Equal(t, many[:1000], bySet["ts-many"].Targets)
	// An existing set without targets decorates as an empty (non-nil) list.
	require.Empty(t, bySet["ts-empty"].Targets)
	require.NotNil(t, bySet["ts-empty"].Targets)
	require.Equal(t, singles, bySet["ts-one"].Targets)
	require.Equal(t, "no targets", bySet["ts-empty"].Name)
}
