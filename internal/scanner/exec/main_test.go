package exec_test

import (
	"os"
	"testing"

	"github.com/xyuxu/xlens/internal/scanner/exec"
)

// TestMain disables the WAF catch-all probe for the exec test suite. The
// probe sends real HTTP to origins; in unit tests the "origins" are fake
// adapters or httptest servers that would either stall (fake, no DNS) or
// be wrongly classified (httptest returns the same 404 for every path —
// a legitimate catch-all signature, but not what these tests exercise).
// The probe's behavior is covered by waf_test.go against a real httptest
// catch-all server with the probe explicitly enabled.
func TestMain(m *testing.M) {
	exec.SetWAFProbeEnabled(false)
	os.Exit(m.Run())
}
