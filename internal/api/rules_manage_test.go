package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/storage/storagetest"
)

const apiManageableTemplate = `id: api-dry-run-test
info:
  name: API DryRun Test
  severity: info
http:
  - method: GET
    path:
      - "{{BaseURL}}/"
    matchers:
      - type: status
        status: [200]
`

func ruleTestContext(method, target string, body []byte) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(method, target, bytes.NewReader(body))
	if body != nil {
		ctx.Request.Header.Set("Content-Type", "application/json")
	}
	return ctx, recorder
}

func TestNucleiTemplateSourceDoesNotTruncate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nuclei-templates")
	if err := os.MkdirAll(filepath.Join(root, "custom"), 0o755); err != nil {
		t.Fatal(err)
	}
	source := apiManageableTemplate + "# " + strings.Repeat("z", 300*1024) + "\n"
	path := filepath.Join(root, "custom", "large.yaml")
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	router := &Router{svc: &service.Services{VulnTemplateRoot: root, VulnTemplateDirs: []string{root}}}
	ctx, recorder := ruleTestContext(http.MethodGet, "/?"+url.Values{"path": {path}}.Encode(), nil)
	router.nucleiTemplateSource(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Source string `json:"source"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Source != source {
		t.Fatalf("source length = %d, want %d", len(response.Source), len(source))
	}
}

func TestCreateNucleiTemplateHotRefreshesEmptyRuntime(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nuclei-templates")
	router := &Router{svc: &service.Services{VulnTemplateRoot: root}}
	payload, _ := json.Marshal(map[string]string{"path": "custom/new.yaml", "source": apiManageableTemplate})
	ctx, recorder := ruleTestContext(http.MethodPost, "/", payload)
	router.createNucleiTemplate(ctx)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if len(router.svc.VulnTemplateDirs) != 1 || !router.svc.VulnConfigured {
		t.Fatalf("runtime not refreshed: dirs=%v configured=%v", router.svc.VulnTemplateDirs, router.svc.VulnConfigured)
	}
	if _, err := os.Stat(filepath.Join(root, "custom", "new.yaml")); err != nil {
		t.Fatal(err)
	}
}

func TestDryRunNucleiTemplateCreatesScanWithSafeOverride(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(dataDir, "nuclei-templates")
	path := filepath.Join(root, "custom", "probe.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(apiManageableTemplate), 0o644); err != nil {
		t.Fatal(err)
	}

	store := storagetest.Open(t)
	if err := store.CreateProject(t.Context(), &asset.Project{
		ID: "proj_rules", Name: "rules", ScopeDomains: []string{"example.com"}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	scans := scan.NewScanService(store, store, store, planner.New(nil),
		scheduler.New(store, queue.New(store), scheduler.Config{}, logger), nil, logger)
	router := &Router{svc: &service.Services{
		Scans: scans, VulnTemplateRoot: root, VulnTemplateDirs: []string{root}, VulnConfigured: true,
	}}
	payload, _ := json.Marshal(map[string]string{
		"project_id": "proj_rules", "target": "https://example.com", "path": path,
	})
	ctx, recorder := ruleTestContext(http.MethodPost, "/", payload)
	router.dryRunNucleiTemplate(ctx)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		ScanID string `json:"scan_id"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	scan, err := store.GetScan(t.Context(), response.ScanID)
	if err != nil {
		t.Fatal(err)
	}
	if scan.Pipeline != "vulnerability_scan" {
		t.Fatalf("pipeline = %s", scan.Pipeline)
	}
	var snapshot policy.ScanPolicy
	if err := json.Unmarshal(scan.Policy, &snapshot); err != nil {
		t.Fatal(err)
	}
	dirs := snapshot.Capability.Vuln.TemplateDirs
	if len(dirs) != 1 || !rules.PathWithin(filepath.Join(dataDir, "nuclei-dry-runs"), dirs[0]) {
		t.Fatalf("unsafe dry-run override: %v", dirs)
	}
	if dirs[0] == path || rules.PathWithin(root, dirs[0]) {
		t.Fatalf("override points at request/source path: %v", dirs)
	}
	staged, err := os.ReadFile(filepath.Join(dirs[0], "template.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(staged) != apiManageableTemplate {
		t.Fatal("dry-run did not copy the selected template")
	}

	payload, _ = json.Marshal(map[string]string{
		"project_id": "proj_rules", "target": "10.0.0.0/24", "path": path,
	})
	ctx, recorder = ruleTestContext(http.MethodPost, "/", payload)
	router.dryRunNucleiTemplate(ctx)
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expansive DryRun target status = %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestDictionarySaveThenPreviewCustomOverride(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nuclei-templates")
	router := &Router{svc: &service.Services{VulnTemplateRoot: root}}
	payload, _ := json.Marshal(map[string]string{"name": "file-fuzz", "content": "custom-admin\ncustom-api\n"})
	ctx, recorder := ruleTestContext(http.MethodPut, "/", payload)
	router.saveDictionary(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save status = %d: %s", recorder.Code, recorder.Body.String())
	}
	ctx, recorder = ruleTestContext(http.MethodGet, "/?name=file-fuzz", nil)
	router.previewDictionary(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("preview status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Items  []string `json:"items"`
		Custom bool     `json:"custom"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Custom || len(response.Items) != 2 || response.Items[0] != "custom-admin" {
		t.Fatalf("unexpected preview: %+v", response)
	}
}
