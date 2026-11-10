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

func TestAIActionAndCheckpointSurviveReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "assist.db")
	require.NoError(t, storage.Migrate(ctx, path))
	db, err := storage.Connect(ctx, path)
	require.NoError(t, err)
	require.NoError(t, storage.NewProjectRepo(db).CreateProject(ctx, &asset.Project{ID: "p-assist", Name: "p-assist", CreatedAt: time.Now()}))
	repo := storage.NewAIRepo(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	run := &ai.Run{
		ID: "air-assist", ProjectID: "p-assist", AssetID: "a1", Kind: ai.KindReconPlanner,
		Mode: ai.ModeAssist, Status: ai.RunWaitingApproval, Provider: "openai", Model: "m1",
		PromptVersion: ai.ReconPromptVersion, CreatedAt: now, StartedAt: &now,
	}
	require.NoError(t, repo.CreateRun(ctx, run))
	action := &ai.Action{
		ID: "aia-1", RunID: run.ID, ProjectID: run.ProjectID, Round: 1, Capability: "crawl",
		Targets: []string{"https://example.test"}, Rate: "normal", Reason: "coverage gap",
		EvidenceRefs: []string{"asset:a1"}, Status: ai.ActionProposed, DedupeKey: "dedupe-1",
		InterruptID: "interrupt-1", CreatedAt: now,
	}
	require.NoError(t, repo.CreateAction(ctx, action))
	require.ErrorIs(t, repo.CreateAction(ctx, &ai.Action{
		ID: "aia-duplicate", RunID: run.ID, ProjectID: run.ProjectID, Round: 2,
		Capability: "crawl", Targets: action.Targets, Rate: "normal", Reason: "duplicate",
		EvidenceRefs: action.EvidenceRefs, Status: ai.ActionProposed, DedupeKey: action.DedupeKey, CreatedAt: now,
	}), model.ErrConflict)
	payload := []byte{0, 1, 0xff, 0, 42}
	require.NoError(t, repo.Set(ctx, run.ID, payload))
	require.NoError(t, repo.Set(ctx, run.ID, append(payload, 99)))
	require.NoError(t, db.Close())

	db, err = storage.Connect(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	repo = storage.NewAIRepo(db)
	gotAction, err := repo.GetAction(ctx, action.ID)
	require.NoError(t, err)
	require.Equal(t, action.InterruptID, gotAction.InterruptID)
	require.Equal(t, action.Targets, gotAction.Targets)
	gotPayload, ok, err := repo.Get(ctx, run.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, append(payload, 99), gotPayload)

	gotAction.Status = ai.ActionApproved
	gotAction.DecidedAt = &now
	run.ActionRound = 1
	run.Summary = "approved"
	require.NoError(t, repo.UpdateAction(ctx, gotAction))
	require.NoError(t, repo.UpdateRun(ctx, run))
	actions, err := repo.ListActions(ctx, ai.ActionQuery{RunID: run.ID, Status: ai.ActionApproved, Limit: 10})
	require.NoError(t, err)
	require.Len(t, actions, 1)
	duplicate, err := repo.FindActionByDedupeKey(ctx, run.ProjectID, action.DedupeKey)
	require.NoError(t, err)
	require.Equal(t, action.ID, duplicate.ID)
	require.NoError(t, repo.Delete(ctx, run.ID))
	_, ok, err = repo.Get(ctx, run.ID)
	require.NoError(t, err)
	require.False(t, ok)
	require.NoError(t, repo.Delete(ctx, run.ID))

	require.NoError(t, storage.NewProjectRepo(db).DeleteProject(ctx, run.ProjectID))
	_, err = repo.GetAction(ctx, action.ID)
	require.ErrorIs(t, err, model.ErrNotFound)
}
