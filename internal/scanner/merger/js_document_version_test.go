package merger

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

func jsDocumentFinding(body []byte) asset.Finding {
	hash := asset.ContentHash(body)
	return asset.Finding{
		Type:   asset.TypeURL,
		Value:  "https://app.example.test/static/app.js",
		Source: "js_document",
		Attrs:  map[string]any{"source": "js_document", "body_hash": hash, "size": len(body)},
		Content: &asset.FindingContent{
			Hash: hash, ContentType: "application/javascript", Body: body,
		},
	}
}

// TestJSDocumentVersionDedupAndRetention pins the content-version lifecycle:
// repeated (URL, body_hash) findings consolidate to one logical observation and
// one content-addressed blob; a changed body creates a second logical version
// while retaining the prior observation/body. Retention never reclaims a blob
// referenced by an observation's attrs.body_hash, and raw JS never lands in
// persisted attrs.
func TestJSDocumentVersionDedupAndRetention(t *testing.T) {
	m, store := newMergerAndStore(t, nil, Strict)
	ctx := context.Background()
	bodyA := []byte(`fetch("/api/v1/items")`)
	bodyB := []byte(`fetch("/api/v2/items")`)
	hashA, hashB := asset.ContentHash(bodyA), asset.ContentHash(bodyB)

	p, err := m.PrepareBatch([]asset.Finding{
		jsDocumentFinding(bodyA),
		jsDocumentFinding(bodyA),
		jsDocumentFinding(bodyB),
	})
	require.NoError(t, err)
	require.Len(t, p.Blobs, 2, "same hash collapses; changed hash is a new blob")
	require.Len(t, p.Observations, 2, "same version collapses; changed hash is a new logical version")
	require.Len(t, p.Assets, 1, "one JS URL asset holds the latest body hash")

	states := map[string]bool{}
	for _, obs := range p.Observations {
		states[obs.State] = true
		require.Equal(t, "js_body:"+obs.Attrs["body_hash"].(string), obs.State)
	}
	require.Contains(t, states, "js_body:"+hashA)
	require.Contains(t, states, "js_body:"+hashB)

	require.NoError(t, store.WriteFindingBatch(ctx, p.Blobs, p.Assets, p.Edges, p.Endpoints, p.Observations, nil))

	// Re-observing the latest body after a change also converges: the changed
	// hash stays one logical version, not a growing new-version row.
	p2, err := m.PrepareBatch([]asset.Finding{jsDocumentFinding(bodyB), jsDocumentFinding(bodyB)})
	require.NoError(t, err)
	require.Len(t, p2.Blobs, 1)
	require.NoError(t, store.WriteFindingBatch(ctx, p2.Blobs, p2.Assets, p2.Edges, p2.Endpoints, p2.Observations, nil))

	observations, err := store.ListObservations(ctx, model.ObservationQuery{ScanID: "s1", SubjectValue: "https://app.example.test/static/app.js"})
	require.NoError(t, err)
	require.Len(t, observations, 2, "duplicate same-hash versions do not append history")
	for _, obs := range observations {
		raw, err := json.Marshal(obs.Attrs)
		require.NoError(t, err)
		require.Contains(t, string(raw), `"body_hash"`)
		require.NotContains(t, string(raw), `fetch("/api`, "raw JS never enters observation attrs")
	}

	// The asset points only at the newest body; the older body is still live
	// evidence for its historical observation and must survive retention.
	_, err = store.PruneContentBlobsBefore(ctx, time.Now().Add(time.Hour))
	require.NoError(t, err)
	for _, check := range []struct {
		hash string
		body []byte
	}{{hashA, bodyA}, {hashB, bodyB}} {
		blob, err := store.GetContentBlob(ctx, check.hash)
		require.NoError(t, err, "observation-referenced JS blob must survive retention")
		require.Equal(t, check.body, blob.Content)
	}

	got, err := store.GetAsset(ctx, asset.ID("p1", asset.TypeURL, "https://app.example.test/static/app.js"))
	require.NoError(t, err)
	require.Equal(t, hashB, got.Attrs["body_hash"], "the asset carries the latest logical version")
}
