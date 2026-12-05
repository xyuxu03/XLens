package api

import (
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/xyuxu/xlens/internal/service"
)

// TestNucleiRuntimeRefreshConcurrentWithReaders is the regression for the
// runtime-state data race: template create/upload/sync refresh
// VulnConfigured/VulnTemplateDirs while REST and MCP handlers page them
// concurrently. Both sides go through the Services accessors now, so
// parallel refresh and reads must be race-free under -race.
func TestNucleiRuntimeRefreshConcurrentWithReaders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nuclei")
	if err := os.MkdirAll(filepath.Join(root, "custom"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "custom", "probe.yaml"), []byte(apiManageableTemplate), 0o644); err != nil {
		t.Fatal(err)
	}
	router := &Router{svc: &service.Services{
		VulnTemplateRoot: root,
		ProxyConfigured:  func() bool { return false },
	}}

	var writers sync.WaitGroup
	for i := 0; i < 2; i++ {
		writers.Add(1)
		go func() {
			defer writers.Done()
			for j := 0; j < 5; j++ {
				if _, err := router.refreshNucleiRuntime(); err != nil {
					t.Errorf("refresh: %v", err)
					return
				}
			}
		}()
	}
	var readers sync.WaitGroup
	for i := 0; i < 2; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for j := 0; j < 10; j++ {
				capCtx, capRecorder := ruleTestContext(http.MethodGet, "/capabilities", nil)
				router.listCapabilities(capCtx)
				if capRecorder.Code != http.StatusOK {
					t.Errorf("capabilities status = %d", capRecorder.Code)
					return
				}
				statsCtx, statsRecorder := ruleTestContext(http.MethodGet, "/", nil)
				router.nucleiTemplateStats(statsCtx)
				if statsRecorder.Code != http.StatusOK {
					t.Errorf("template stats status = %d", statsRecorder.Code)
					return
				}
				if _, err := router.loadNucleiTemplates(false); err != nil {
					t.Errorf("load templates: %v", err)
					return
				}
				router.svc.VulnRuntime()
			}
		}()
	}
	readers.Wait()
	writers.Wait()

	// The final state is intact: the managed root was appended exactly once
	// (duplicate-root guard), and the seeded template keeps the runtime
	// configured.
	configured, dirs := router.svc.VulnRuntime()
	if !configured {
		t.Fatal("concurrent refreshes lost the configured state")
	}
	counts := map[string]int{}
	for _, dir := range dirs {
		counts[filepath.Clean(dir)]++
	}
	if counts[filepath.Clean(root)] != 1 {
		t.Fatalf("managed root must be listed exactly once, got %v", dirs)
	}
}
