package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/servicetest"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func TestAIReconRunnerEnforcesScopeAtValidateAndStart(t *testing.T) {
	ctx := context.Background()
	store := storagetest.Open(t)
	require.NoError(t, store.CreateProject(ctx, &asset.Project{
		ID: "p-ai-recon", Name: "ai-recon", ScopeDomains: []string{"example.test"}, CreatedAt: time.Now(),
	}))
	runner := service.NewAIReconRunner(servicetest.NewScanSvc(store))
	action := &ai.Action{
		ID: "aia-scope", ProjectID: "p-ai-recon", Capability: "crawl",
		Targets: []string{"https://evil.test"}, Rate: "normal",
	}
	require.Error(t, runner.Validate(ctx, action))
	_, err := runner.Start(ctx, action)
	require.Error(t, err)
	scans, err := store.ListScans(ctx, model.ScanQuery{ProjectID: "p-ai-recon", Limit: 10})
	require.NoError(t, err)
	require.Empty(t, scans, "an out-of-scope start must not persist a scan")

	action.Targets = []string{"https://example.test"}
	require.NoError(t, runner.Validate(ctx, action))
	scanID, err := runner.Start(ctx, action)
	require.NoError(t, err)
	require.NotEmpty(t, scanID)
	scans, err = store.ListScans(ctx, model.ScanQuery{ProjectID: "p-ai-recon", Limit: 10})
	require.NoError(t, err)
	require.Len(t, scans, 1)
	require.Equal(t, "crawl", scans[0].Pipeline)
}

func TestAIReconRunnerRejectsExpansiveAndDangerousRequests(t *testing.T) {
	runner := service.NewAIReconRunner(servicetest.NewScanSvc(storagetest.Open(t)))
	for _, action := range []*ai.Action{
		{ProjectID: "p", Capability: "port", Targets: []string{"10.0.0.0/8"}, Rate: "normal"},
		{ProjectID: "p", Capability: "nuclei", Targets: []string{"https://example.test"}, Rate: "normal"},
		{ProjectID: "p", Capability: "crawl", Targets: []string{"https://example.test"}, Rate: "fast"},
		{ProjectID: "p", Capability: "subdomain", Targets: []string{"www.example.test"}, Rate: "normal"},
	} {
		require.Error(t, runner.Validate(context.Background(), action))
	}
}
