package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// TestAssetContentAccessAndModes pins GET /assets/:id/content:
//   - viewers are refused (raw evidence routinely carries credentials/PII);
//   - admin/system_admin get a UTF-8 text preview as JSON;
//   - PDF/binary bodies are 415 in preview mode and raw attachments in
//     download mode, always with nosniff and Content-Disposition (HTML/JS
//     must never render inline in the console origin);
//   - an optional project_id pins project isolation (mismatch is 404);
//   - a missing body_hash / unknown asset is 404.
func TestAssetContentAccessAndModes(t *testing.T) {
	env := newSPWEnv(t)
	ctx := t.Context()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	seed := func(id, projectID string, body []byte, contentType string) {
		t.Helper()
		hash := asset.ContentHash(body)
		require.NoError(t, env.store.PutContentBlob(ctx, hash, contentType, body))
		require.NoError(t, env.store.UpsertAsset(ctx, &asset.Asset{
			ID: id, ProjectID: projectID, Type: asset.TypeSecret, Value: "secret-" + id,
			Attrs: map[string]any{"kind": "aws-access-key-id", "body_hash": hash},
			Tags:  []string{}, FirstSeen: now, LastSeen: now,
		}))
	}

	textBody := []byte("api_key = AKIAIOSFODNN7EXAMPLE")
	seed("a-text", ruleP1, textBody, "text/plain; charset=utf-8")
	pdfBody := append([]byte("%PDF-1.4\n"), 0x00, 0x01, 0xFF, 0xFE)
	seed("a-pdf", ruleP1, pdfBody, "application/pdf")
	// A body whose stored type claims HTML/JS: preview is safe JSON, download
	// is a forced attachment. Neither may render inline.
	htmlBody := []byte("<html><script>alert(document.cookie)</script></html>")
	seed("a-html", ruleP1, htmlBody, "text/html; charset=utf-8")
	// Invalid UTF-8 with a text content type still cannot be previewed as text.
	seed("a-bin", ruleP1, []byte{0xFF, 0xFE, 0x00}, "text/plain; charset=utf-8")
	// No body_hash at all.
	require.NoError(t, env.store.UpsertAsset(ctx, &asset.Asset{
		ID: "a-nohash", ProjectID: ruleP1, Type: asset.TypeSecret, Value: "no-hash",
		Attrs: map[string]any{"kind": "aws-access-key-id"}, Tags: []string{},
		FirstSeen: now, LastSeen: now,
	}))

	// Viewer: 403, no body leaked.
	rec := env.do(t, http.MethodGet, "viewer", "/api/v1/assets/a-text/content", "")
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "viewer role cannot access")
	require.NotContains(t, rec.Body.String(), "AKIAIOSFODNN7EXAMPLE")

	// Admin: UTF-8 preview JSON.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/a-text/content", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	var preview map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &preview))
	require.Equal(t, "text/plain; charset=utf-8", preview["content_type"])
	require.Equal(t, "utf-8", preview["encoding"])
	require.Equal(t, string(textBody), preview["body"])

	// system_admin has the same read privilege.
	rec = env.do(t, http.MethodGet, "sys", "/api/v1/assets/a-text/content", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// Project isolation: a mismatched project_id is an unobservable 404; the
	// owning project resolves (including by public seq).
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/a-text/content?project_id="+ruleP2, "")
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/a-text/content?project_id="+ruleP1, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/a-text/content?project_id=1", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// Binary preview (PDF and non-UTF8 text) is 415, never a lossy string.
	for _, id := range []string{"a-pdf", "a-bin"} {
		rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/"+id+"/content", "")
		require.Equal(t, http.StatusUnsupportedMediaType, rec.Code, id+": "+rec.Body.String())
	}

	// PDF download: raw bytes, octet-stream, attachment, nosniff.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/a-pdf/content?download=1", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, pdfBody, rec.Body.Bytes(), "raw bytes must round-trip")
	require.Equal(t, "application/octet-stream", rec.Header().Get("Content-Type"))
	require.True(t, strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment;"),
		"Content-Disposition: %q", rec.Header().Get("Content-Disposition"))
	require.NotContains(t, rec.Header().Get("Content-Disposition"), "inline")
	require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))

	// HTML/JS evidence is still a forced attachment, never inline.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/a-html/content?download=true", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, htmlBody, rec.Body.Bytes())
	require.Equal(t, "application/octet-stream", rec.Header().Get("Content-Type"))
	require.True(t, strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment;"))
	// The preview mode for HTML is JSON, not an executable document.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/a-html/content", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "application/json")

	// No body_hash → 404; unknown asset → 404.
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/a-nohash/content", "")
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "asset content not found")
	rec = env.do(t, http.MethodGet, "admin", "/api/v1/assets/no-such-asset/content", "")
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}
