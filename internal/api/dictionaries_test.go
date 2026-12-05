package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/rulesdata"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

func newDictionaryRouter(t *testing.T) *Router {
	t.Helper()
	// Install a rule-data loader pointing at the repository's bundled rule
	// assets so Seed finds the seeds exactly like a release deployment would
	// (the rules package's TestMain does not run inside this test binary).
	dataDir := t.TempDir()
	dst := filepath.Join(dataDir, "rules")
	require.NoError(t, os.MkdirAll(dst, 0o755))
	copyRulesData(t, filepath.Join("..", "rules-data"), dst)
	rules.UseSeedAssets(rulesdata.New(dataDir, nil))

	store := storagetest.Open(t)
	svc := rules.NewDictionaryService(store.DictionaryRepo)
	if _, err := svc.Seed(t.Context()); err != nil {
		t.Fatalf("seed dictionaries: %v", err)
	}
	return &Router{svc: &service.Services{Dictionaries: svc}}
}

func copyRulesData(t *testing.T, src, dst string) {
	t.Helper()
	entries, err := os.ReadDir(src)
	require.NoError(t, err, "rules-data source dir missing")
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if e.IsDir() {
			require.NoError(t, os.MkdirAll(d, 0o755))
			copyRulesData(t, s, d)
			continue
		}
		data, err := os.ReadFile(s)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(d, data, 0o644))
	}
}

func TestDictionaryListCards(t *testing.T) {
	router := newDictionaryRouter(t)
	ctx, recorder := ruleTestContext(http.MethodGet, "/", nil)
	router.listDictionaries(ctx)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var res struct {
		Items []rules.DictionaryCard `json:"items"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &res))
	require.Len(t, res.Items, 3, "the catalog is fixed: three dictionaries")
	byName := map[string]rules.DictionaryCard{}
	for _, card := range res.Items {
		byName[card.Name] = card
	}
	require.Contains(t, byName, "subdomain-brute")
	require.Contains(t, byName, "web-dir")
	require.Contains(t, byName, "weak-password")
	require.Positive(t, byName["subdomain-brute"].Entries)
	require.Equal(t, "credential", byName["weak-password"].Family)
	require.Positive(t, byName["weak-password"].Usernames)
	require.Positive(t, byName["weak-password"].Passwords)
	require.False(t, byName["web-dir"].Modified)
}

func TestDictionaryAppendEntriesDeleteAndPaging(t *testing.T) {
	router := newDictionaryRouter(t)

	// Append (with an in-batch duplicate).
	payload, _ := json.Marshal(map[string]any{"name": "web-dir", "values": []string{"zz-api-test-path", "zz-api-test-path", "admin"}})
	ctx, recorder := ruleTestContext(http.MethodPost, "/", payload)
	router.appendDictionaryEntries(ctx)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var appended struct {
		Added   int `json:"added"`
		Skipped int `json:"skipped"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &appended))
	require.Equal(t, 1, appended.Added)
	require.GreaterOrEqual(t, appended.Skipped, 1)

	// Unknown dictionary → validation error.
	payload, _ = json.Marshal(map[string]any{"name": "nope", "values": []string{"x"}})
	ctx, recorder = ruleTestContext(http.MethodPost, "/", payload)
	router.appendDictionaryEntries(ctx)
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code)

	// Credential dictionary requires the kind half.
	payload, _ = json.Marshal(map[string]any{"name": "weak-password", "values": []string{"x"}})
	ctx, recorder = ruleTestContext(http.MethodPost, "/", payload)
	router.appendDictionaryEntries(ctx)
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code)

	// Search + paging.
	q := url.Values{"name": {"web-dir"}, "search": {"zz-api-test-path"}}
	ctx, recorder = ruleTestContext(http.MethodGet, "/?"+q.Encode(), nil)
	router.listDictionaryEntries(ctx)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var page struct {
		Items    []rules.DictionaryEntry `json:"items"`
		Total    int                     `json:"total"`
		Offset   int                     `json:"offset"`
		Limit    int                     `json:"limit"`
		Modified bool                    `json:"modified"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &page))
	require.Equal(t, 1, page.Total)
	require.Len(t, page.Items, 1)
	require.NotZero(t, page.Items[0].ID)
	require.Equal(t, "zz-api-test-path", page.Items[0].Value)
	require.True(t, page.Modified, "an append marks the dictionary modified")

	// Entry-level delete by id.
	q = url.Values{"name": {"web-dir"}, "ids": {strconv.FormatInt(page.Items[0].ID, 10) + ",999999"}}
	ctx, recorder = ruleTestContext(http.MethodDelete, "/?"+q.Encode(), nil)
	router.deleteDictionaryEntries(ctx)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var deleted struct {
		Deleted int `json:"deleted"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &deleted))
	require.Equal(t, 1, deleted.Deleted)

	// Malformed ids are a client error.
	q = url.Values{"name": {"web-dir"}, "ids": {"abc"}}
	ctx, recorder = ruleTestContext(http.MethodDelete, "/?"+q.Encode(), nil)
	router.deleteDictionaryEntries(ctx)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestDictionaryImportExportReset(t *testing.T) {
	router := newDictionaryRouter(t)

	// Multipart TXT import is additive.
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	require.NoError(t, mw.WriteField("name", "weak-password"))
	require.NoError(t, mw.WriteField("kind", "password"))
	fw, err := mw.CreateFormFile("file", "import.txt")
	require.NoError(t, err)
	_, err = fw.Write([]byte("zz-imported-pass\nzz-imported-pass\nroot\n"))
	require.NoError(t, err)
	require.NoError(t, mw.Close())
	req := httptest.NewRequest(http.MethodPost, "/", body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	recorder := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(recorder)
	ginCtx.Request = req
	router.importDictionary(ginCtx)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var imported struct {
		Added   int `json:"added"`
		Skipped int `json:"skipped"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &imported))
	require.Equal(t, 1, imported.Added)
	require.Equal(t, 1, imported.Skipped)

	// Export: wordlist dictionary exports as a text/plain attachment.
	ctx, recorder := ruleTestContext(http.MethodGet, "/?"+url.Values{"name": {"web-dir"}}.Encode(), nil)
	router.exportDictionary(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Header().Get("Content-Disposition"), "attachment")
	require.Contains(t, recorder.Body.String(), "admin", "seeded content is exportable")

	// Export of the credential dictionary requires the kind.
	ctx, recorder = ruleTestContext(http.MethodGet, "/?"+url.Values{"name": {"weak-password"}}.Encode(), nil)
	router.exportDictionary(ctx)
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code)

	q := url.Values{"name": {"weak-password"}, "kind": {"password"}}
	ctx, recorder = ruleTestContext(http.MethodGet, "/?"+q.Encode(), nil)
	router.exportDictionary(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), "zz-imported-pass")

	// Reset deletes the operator content and replays the seeds.
	payload, _ := json.Marshal(map[string]string{"name": "web-dir"})
	ctx, recorder = ruleTestContext(http.MethodPost, "/", payload)
	router.resetDictionary(ctx)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var reset struct {
		Entries int `json:"entries"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &reset))
	require.Positive(t, reset.Entries)

	q = url.Values{"name": {"web-dir"}, "search": {"zz-api-test-path"}}
	ctx, recorder = ruleTestContext(http.MethodGet, "/?"+q.Encode(), nil)
	router.listDictionaryEntries(ctx)
	var pageAfterReset struct {
		Total    int  `json:"total"`
		Modified bool `json:"modified"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &pageAfterReset))
	require.Equal(t, 0, pageAfterReset.Total, "operator content is gone after reset")
	require.False(t, pageAfterReset.Modified, "reset returns the dictionary to its unmodified seed state")
}
