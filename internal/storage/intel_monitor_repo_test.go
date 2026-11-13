package storage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/enrich/monitor"
)

func TestIntelMonitorRepoLifecycle(t *testing.T) {
	store, ctx := newStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	next := now.Add(time.Hour)
	m := &monitor.Monitor{
		ID: "im-test", Name: "示例", Kind: monitor.KindGitHub, Query: "example.com",
		Cron: "0 3 * * *", Enabled: true, NextRunAt: &next, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateMonitor(ctx, m))
	require.Equal(t, 1, m.Seq)

	due, err := store.ListDueMonitors(ctx, now.Add(2*time.Hour))
	require.NoError(t, err)
	require.Len(t, due, 1)

	run := &monitor.Run{ID: "ir-test", MonitorID: m.ID, Status: "running", StartedAt: now}
	require.NoError(t, store.CreateMonitorRun(ctx, run))
	finished := now.Add(time.Second)
	run.Status = "completed"
	run.Total = 2
	run.NewCount = 1
	run.FinishedAt = &finished
	require.NoError(t, store.UpdateMonitorRun(ctx, run))

	items := []monitor.Item{
		{Fingerprint: "f1", Title: "repo/a.js", URL: "https://github.com/repo/a.js", Severity: "LEAK"},
		{Fingerprint: "f2", Title: "repo/b.js", URL: "https://github.com/repo/b.js", Severity: "LEAK"},
	}
	added, err := store.UpsertResults(ctx, m.ID, monitor.KindGitHub, items, now)
	require.NoError(t, err)
	require.Equal(t, 2, added)
	added, err = store.UpsertResults(ctx, m.ID, monitor.KindGitHub, items, now.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, 0, added)

	results, err := store.ListResults(ctx, m.ID, 10)
	require.NoError(t, err)
	require.Len(t, results, 2)

	runs, err := store.ListMonitorRuns(ctx, m.ID, 10)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.Equal(t, "completed", runs[0].Status)

	require.NoError(t, store.DeleteMonitor(ctx, m.ID))
	results, err = store.ListResults(ctx, m.ID, 10)
	require.NoError(t, err)
	require.Empty(t, results)
	runs, err = store.ListMonitorRuns(ctx, m.ID, 10)
	require.NoError(t, err)
	require.Empty(t, runs)
}
