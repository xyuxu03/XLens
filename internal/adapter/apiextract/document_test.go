package apiextract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

func TestExtractEmitsJSDocumentAndSharesFetch(t *testing.T) {
	body := []byte(`fetch("/api/orders");\n`)
	var fetches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	var documents []capability.JSDocumentResult
	var endpoints []capability.ExtractCandidate
	ad := New(Config{}, nil)
	require.NoError(t, ad.Extract(context.Background(), capability.ExtractQuery{
		Records: []capability.ExtractRecord{{URL: srv.URL + "/app.js", Method: http.MethodGet, StatusCode: http.StatusOK}},
		JS:      true,
	},
		func(c capability.ExtractCandidate) error { endpoints = append(endpoints, c); return nil },
		func(capability.SecretResult) error { return nil },
		func(capability.DomainResult) error { return nil },
		func(d capability.JSDocumentResult) error { documents = append(documents, d); return nil },
	))

	require.Equal(t, int32(1), fetches.Load(), "the document fetch is shared by every JS miner")
	require.Len(t, documents, 1)
	doc := documents[0]
	sum := sha256.Sum256(body)
	require.Equal(t, srv.URL+"/app.js", doc.URL)
	require.Equal(t, hex.EncodeToString(sum[:]), doc.BodyHash)
	require.Equal(t, len(body), doc.Size)
	require.Equal(t, body, doc.Body)
	require.Equal(t, 1, doc.StaticCalls)
	require.Equal(t, 1, doc.Candidates)
	require.Contains(t, endpoints, capability.ExtractCandidate{
		Method: http.MethodGet, URL: srv.URL + "/api/orders",
		Source: "js", Confidence: "candidate", From: srv.URL + "/app.js",
	})
}
