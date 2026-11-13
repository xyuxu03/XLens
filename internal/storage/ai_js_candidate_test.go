package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

// TestAIEndpointCandidatesStayOutOfFacts verifies the AI boundary: AI output
// is stored as a candidate, and only a deterministic parser (UpsertEndpoint)
// promotes it into the canonical endpoint table.
func TestAIEndpointCandidatesStayOutOfFacts(t *testing.T) {
	ctx := context.Background()
	store := storagetest.Open(t)
	storagetest.SeedProject(t, store, "p1")

	written, err := store.WriteJSEndpoints(ctx, "p1", "", []ai.JSEndpoint{{
		Method:       "get",
		URL:          "https://app.example.com/api/user/profile",
		Params:       []ai.Param{{Name: "id", In: "query"}},
		Confidence:   "candidate",
		From:         "https://app.example.com/main.js",
		EvidenceRefs: []string{"https://app.example.com/main.js"},
	}})
	require.NoError(t, err)
	require.Equal(t, 1, written)

	// The canonical endpoint table must stay empty.
	endpoints, err := store.ListEndpoints(ctx, model.EndpointQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Empty(t, endpoints, "AI must never write canonical endpoints")

	candidates, err := store.ListEndpointCandidates(ctx, model.EndpointCandidateQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	require.Equal(t, "GET", candidates[0].Method)
	require.Empty(t, candidates[0].PromotedEndpointID)
	require.Equal(t, []string{"https://app.example.com/main.js"}, candidates[0].EvidenceRefs)

	// A deterministic rule parser reproduces the same method+URL.
	now := time.Now().UTC()
	require.NoError(t, store.UpsertEndpoint(ctx, &model.Endpoint{
		ID: "ep1", ProjectID: "p1", Method: "GET", URL: "https://app.example.com/api/user/profile",
		Confidence: "candidate", Source: "js", FirstSeen: now, LastSeen: now,
	}))

	candidates, err = store.ListEndpointCandidates(ctx, model.EndpointCandidateQuery{ProjectID: "p1"})
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	require.Equal(t, "ep1", candidates[0].PromotedEndpointID, "rule-parsed endpoint promotes the candidate")

	promoted := true
	only, err := store.ListEndpointCandidates(ctx, model.EndpointCandidateQuery{ProjectID: "p1", Promoted: &promoted})
	require.NoError(t, err)
	require.Len(t, only, 1)
}
