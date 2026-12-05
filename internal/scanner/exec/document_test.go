package exec_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

type documentExtractor struct{}

func (documentExtractor) Extract(_ context.Context, _ capability.ExtractQuery,
	_ func(capability.ExtractCandidate) error, _ func(capability.SecretResult) error,
	_ func(capability.DomainResult) error,
	emit func(capability.JSDocumentResult) error) error {
	return emit(capability.JSDocumentResult{
		URL: "http://example.com/static/app.js", ContentType: "application/javascript",
		StatusCode: 200, Size: 7, BodyHash: asset.ContentHash([]byte("fetch()")), Body: []byte("fetch()"),
		StaticCalls: 1, Candidates: 1,
	})
}

func TestAPIExtractJSDocumentReachesExistingSinkChain(t *testing.T) {
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")
	storagetest.SeedScan(t, store, "p1", "s1")
	job := &model.Job{
		ID: "job-js-document", ScanID: "s1", StageID: "st-s1", Capability: "api_extract",
		Inputs:      json.RawMessage(`[{"url":"http://example.com/static/app.js","method":"GET","status_code":200}]`),
		Policy:      json.RawMessage(`{"timeout":30000000000,"capability":{},"enforcement":{"egress":{}}}`),
		MaxAttempts: 1,
	}
	created, err := store.EnqueueJob(context.Background(), job)
	require.NoError(t, err)
	require.True(t, created)
	leased, err := store.LeaseJob(context.Background(), "api_extract", "test", time.Minute)
	require.NoError(t, err)
	require.Equal(t, job.ID, leased.ID)
	job.Attempt = leased.Attempt
	job.LeaseToken = leased.LeaseToken

	var findings []asset.Finding
	executor := exec.APIExtract(documentExtractor{}, exec.ExtractQuery(policy.ExecutionPolicy{}, policy.DefaultExtract())).WithOutputs(store)
	require.NoError(t, executor.Execute(context.Background(), job, func(_ context.Context, f asset.Finding) error {
		findings = append(findings, f)
		return nil
	}))

	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, asset.TypeURL, f.Type)
	require.Equal(t, "http://example.com/static/app.js", f.Value)
	require.Equal(t, "js_document", f.Source)
	require.Equal(t, asset.ContentHash([]byte("fetch()")), f.Attrs["body_hash"])
	require.NotNil(t, f.Content)
	require.Equal(t, []byte("fetch()"), f.Content.Body)
	require.Len(t, f.Relations, 1)
	require.Equal(t, asset.RelBelongsTo, f.Relations[0].Relation)

	outputs, err := store.ListStageOutputs(context.Background(), "st-s1", 0, 10)
	require.NoError(t, err)
	require.Len(t, outputs, 1)
	require.NotEmpty(t, outputs[0].Record)
	// JSONB normalizes whitespace/key order; assert the decoded value instead
	// of a compact JSON byte substring.
	var record map[string]any
	require.NoError(t, json.Unmarshal(outputs[0].Record, &record))
	require.Equal(t, asset.ContentHash([]byte("fetch()")), record["body_hash"])
	_, hasBody := record["body"]
	require.False(t, hasBody, "the stage record is content-addressed, never raw source")
}
