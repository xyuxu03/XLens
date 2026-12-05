package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/service"
)

func testNucleiArchive(t *testing.T) []byte {
	t.Helper()
	var raw bytes.Buffer
	archive := zip.NewWriter(&raw)
	entry, err := archive.Create("nuclei-templates-main/http/sync-test.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(apiManageableTemplate)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

func resetNucleiSyncStatus(t *testing.T) {
	t.Helper()
	oldClientFactory := newNucleiSyncHTTPClient
	newNucleiSyncHTTPClient = func() (*http.Client, error) {
		return netx.GuardedClient(nil, "", netx.Rules{AllowIP: func(netip.Addr) bool { return true }})
	}
	t.Cleanup(func() { newNucleiSyncHTTPClient = oldClientFactory })
	nucleiSyncJob.Lock()
	nucleiSyncJob.status = nucleiSyncStatus{Status: "idle"}
	nucleiSyncJob.Unlock()
	t.Cleanup(func() {
		nucleiSyncJob.Lock()
		nucleiSyncJob.status = nucleiSyncStatus{Status: "idle"}
		nucleiSyncJob.Unlock()
	})
}

func TestExtractZipSkipsNonTemplateYAML(t *testing.T) {
	var raw bytes.Buffer
	archive := zip.NewWriter(&raw)
	files := map[string]string{
		// GitHub Actions workflows are YAML but not nuclei templates.
		"nuclei-templates-main/.github/workflows/ci.yml": "name: ci\non: push\n",
		"nuclei-templates-main/profiles/aws.yaml":        "profile: aws\n",
		"nuclei-templates-main/README.md":                "# templates\n",
		"nuclei-templates-main/http/sync-test.yaml":      apiManageableTemplate,
	}
	for name, content := range files {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	reader, err := zip.NewReader(bytes.NewReader(raw.Bytes()), int64(raw.Len()))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	extracted, err := extractZipTemplates(reader, root)
	if err != nil {
		t.Fatalf("non-template YAML must not abort the sync: %v", err)
	}
	if extracted != 1 {
		t.Fatalf("extracted = %d, want 1", extracted)
	}
	// The archive wrapper directory is stripped: the unified root contains
	// http/... directly, not nuclei-templates-main/http/....
	if _, err := os.Stat(root + "/http/sync-test.yaml"); err != nil {
		t.Fatalf("template was not stored at unified root: %v", err)
	}
	if _, err := os.Stat(root + "/nuclei-templates-main"); !os.IsNotExist(err) {
		t.Fatalf("archive wrapper directory must not be preserved")
	}
}

func TestNucleiSyncBlocksPrivateDNSAnswerBeforeRequest(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer server.Close()
	oldClientFactory := newNucleiSyncHTTPClient
	newNucleiSyncHTTPClient = func() (*http.Client, error) {
		rules := netx.PublicOnlyRules()
		rules.LookupIPAddr = func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		}
		return netx.GuardedClient(nil, "", rules)
	}
	t.Cleanup(func() { newNucleiSyncHTTPClient = oldClientFactory })
	router := &Router{svc: &service.Services{VulnTemplateRoot: t.TempDir()}}
	raw := strings.Replace(server.URL, "127.0.0.1", "rebind.test", 1)
	_, _, err := router.downloadCommunityArchive(context.Background(), raw, t.TempDir())
	require.ErrorIs(t, err, netx.DestinationDenied)
	require.Zero(t, hits.Load())
}

func TestNucleiSyncContinuesAfterRequestCancellation(t *testing.T) {
	resetNucleiSyncStatus(t)
	archive := testNucleiArchive(t)
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		startedOnce.Do(func() { close(started) })
		<-release
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(archive)
	}))
	defer server.Close()
	oldSources := nucleiCommunitySources
	nucleiCommunitySources = []nucleiCommunityCandidate{{name: "local-test", url: server.URL}}
	t.Cleanup(func() { nucleiCommunitySources = oldSources })

	router := &Router{svc: &service.Services{VulnTemplateRoot: t.TempDir()}}
	requestCtx, cancelRequest := context.WithCancel(context.Background())
	ctx, recorder := ruleTestContext(http.MethodPost, "/", nil)
	ctx.Request = ctx.Request.WithContext(requestCtx)
	router.syncNucleiTemplates(ctx)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("start status = %d: %s", recorder.Code, recorder.Body.String())
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("background download did not start")
	}

	// A duplicate submission only observes the current job; it must not start
	// another HTTP download or replace its state.
	secondCtx, secondRecorder := ruleTestContext(http.MethodPost, "/", nil)
	router.syncNucleiTemplates(secondCtx)
	if secondRecorder.Code != http.StatusAccepted || !currentNucleiSyncStatus().Running {
		t.Fatalf("duplicate status = %d: %s", secondRecorder.Code, secondRecorder.Body.String())
	}
	cancelRequest() // simulates browser/proxy disconnect after the POST returned
	close(release)

	var final nucleiSyncStatus
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		final = currentNucleiSyncStatus()
		if final.Status == "completed" || final.Status == "failed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if final.Status != "completed" {
		t.Fatalf("sync after request cancellation = %+v", final)
	}
	if final.Running || final.Extracted != 1 || final.Total != 1 || final.Source != "local-test" {
		t.Fatalf("unexpected final status: %+v", final)
	}
	if hits.Load() != 1 {
		t.Fatalf("download count = %d, want 1", hits.Load())
	}

	statusCtx, statusRecorder := ruleTestContext(http.MethodGet, "/", nil)
	router.getNucleiSyncStatus(statusCtx)
	if statusRecorder.Code != http.StatusOK {
		t.Fatalf("status endpoint = %d", statusRecorder.Code)
	}
	var fromAPI nucleiSyncStatus
	if err := json.Unmarshal(statusRecorder.Body.Bytes(), &fromAPI); err != nil {
		t.Fatal(err)
	}
	if fromAPI.Status != "completed" || fromAPI.Extracted != 1 {
		t.Fatalf("status response = %+v", fromAPI)
	}
}

func TestNucleiSyncFailureIsReportedByStatusNotLongRequest500(t *testing.T) {
	resetNucleiSyncStatus(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	oldSources := nucleiCommunitySources
	nucleiCommunitySources = []nucleiCommunityCandidate{{name: "broken-test", url: server.URL}}
	t.Cleanup(func() { nucleiCommunitySources = oldSources })

	router := &Router{svc: &service.Services{VulnTemplateRoot: t.TempDir()}}
	ctx, recorder := ruleTestContext(http.MethodPost, "/", nil)
	router.syncNucleiTemplates(ctx)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("start status = %d: %s", recorder.Code, recorder.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status := currentNucleiSyncStatus()
		if status.Status == "failed" {
			if status.Error == "" || status.Running {
				t.Fatalf("invalid failed status: %+v", status)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("failed sync did not reach terminal state: %+v", currentNucleiSyncStatus())
}
