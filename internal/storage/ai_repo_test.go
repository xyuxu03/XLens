package storage_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage"
)

func TestAIRepoRoundtripCacheAndProjectCascade(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ai.db")
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, storage.NewProjectRepo(db).CreateProject(ctx, &asset.Project{
		ID: "p-ai", Name: "p-ai", CreatedAt: time.Now().UTC(),
	}))
	repo := storage.NewAIRepo(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	run := &ai.Run{
		ID: "air-1", ProjectID: "p-ai", AssetID: "a1", Kind: ai.KindServiceInsight,
		Status: ai.RunRunning, Provider: "openai", Model: "m1", PromptVersion: ai.PromptVersion,
		ModelCalls: 1, CreatedAt: now, StartedAt: &now,
	}
	require.NoError(t, repo.CreateRun(ctx, run))
	run.Status, run.OutputTokens, run.InputTokens = ai.RunCompleted, 20, 80
	run.FinishedAt = &now
	require.NoError(t, repo.UpdateRun(ctx, run))
	gotRun, err := repo.GetRun(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, ai.RunCompleted, gotRun.Status)
	require.Equal(t, 80, gotRun.InputTokens)

	insight := &ai.Insight{
		ID: "aii-1", RunID: run.ID, ProjectID: "p-ai", AssetID: "a1", Kind: ai.KindServiceInsight,
		Summary: "SSH service", Labels: []string{"ssh"}, Confidence: "high", Verification: ai.VerificationInferred,
		EvidenceRefs: []string{"asset:a1"}, Payload: []byte(`{"service_name":"OpenSSH"}`),
		Provider: "openai", Model: "m1", PromptVersion: ai.PromptVersion, EvidenceHash: "hash-1", CreatedAt: now,
	}
	require.NoError(t, repo.CreateInsight(ctx, insight))
	gotInsight, err := repo.GetInsight(ctx, insight.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"ssh"}, gotInsight.Labels)
	require.JSONEq(t, `{"service_name":"OpenSSH"}`, string(gotInsight.Payload))

	cached, err := repo.FindCachedInsight(ctx, "p-ai", "a1", "hash-1", "openai", "m1", ai.PromptVersion)
	require.NoError(t, err)
	require.Equal(t, insight.ID, cached.ID)
	miss, err := repo.FindCachedInsight(ctx, "p-ai", "a1", "other", "openai", "m1", ai.PromptVersion)
	require.NoError(t, err)
	require.Nil(t, miss)
	runs, err := repo.ListRuns(ctx, ai.RunQuery{ProjectID: "p-ai", Limit: 10})
	require.NoError(t, err)
	require.Len(t, runs, 1)
	insights, err := repo.ListInsights(ctx, ai.InsightQuery{AssetID: "a1", Limit: 10})
	require.NoError(t, err)
	require.Len(t, insights, 1)

	require.NoError(t, storage.NewProjectRepo(db).DeleteProject(ctx, "p-ai"))
	_, err = repo.GetRun(ctx, run.ID)
	require.ErrorIs(t, err, model.ErrNotFound)
	_, err = repo.GetInsight(ctx, insight.ID)
	require.ErrorIs(t, err, model.ErrNotFound)
}
