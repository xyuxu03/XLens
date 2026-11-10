package storage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/enrich/icp"
)

func TestICPTaskRepoCRUD(t *testing.T) {
	store, ctx := newStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	task := &icp.Task{
		ID:        "icp-test-1",
		ProjectID: "p1",
		Name:      "示例企业",
		Query:     "example.com",
		QueryType: "web",
		Status:    icp.TaskPending,
		MaxPages:  10,
		CreatedAt: now,
	}
	require.NoError(t, store.CreateICPTask(ctx, task))
	require.Equal(t, 1, task.Seq)

	started := now.Add(time.Second)
	finished := now.Add(3 * time.Second)
	task.Status = icp.TaskCompleted
	task.StartedAt = &started
	task.FinishedAt = &finished
	task.Records = []icp.Record{{Domain: "example.com", UnitName: "示例公司", ServiceLicence: "京ICP备1号-1"}}
	task.RecordCount = 1
	task.Total = 1
	task.Pages = 1
	require.NoError(t, store.UpdateICPTask(ctx, task))

	got, err := store.GetICPTask(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, icp.TaskCompleted, got.Status)
	require.Equal(t, 1, got.Seq)
	require.Equal(t, 10, got.MaxPages)
	require.Equal(t, 1, got.RecordCount)
	require.Len(t, got.Records, 1)
	require.Equal(t, "示例公司", got.Records[0].UnitName)
	require.NotNil(t, got.StartedAt)

	bySeq, err := store.GetICPTaskBySeq(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, task.ID, bySeq.ID)

	// List omits records but keeps counters.
	items, err := store.ListICPTasks(ctx, icp.TaskQuery{ProjectID: "p1", Limit: 10})
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Empty(t, items[0].Records)
	require.Equal(t, 1, items[0].RecordCount)

	n, err := store.CountICPTasks(ctx, icp.TaskQuery{Status: string(icp.TaskCompleted)})
	require.NoError(t, err)
	require.Equal(t, 1, n)

	require.NoError(t, store.DeleteICPTask(ctx, task.ID))
	_, err = store.GetICPTask(ctx, task.ID)
	require.Error(t, err)
}
