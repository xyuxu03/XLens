package scheduler

import (
	"os"
	"testing"

	"github.com/xyuxu/xlens/internal/scanner/exec"
)

// TestMain disables the WAF catch-all probe for the scheduler test suite:
// the suite drives real exec.Crawl/VulnScan executors against httptest
// servers that return the same body for many paths (e.g. an OpenAPI spec
// server), which the probe would classify as catch-all and drop, breaking
// the api-extract end-to-end test. The probe itself is covered in the exec
// package's waf_test.go.
func TestMain(m *testing.M) {
	exec.SetWAFProbeEnabled(false)
	os.Exit(m.Run())
}
