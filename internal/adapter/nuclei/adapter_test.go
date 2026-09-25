package nuclei

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
)

// minimalTemplate is a valid nuclei v3 http template used to exercise engine
// construction without pulling in the embedded 13k template set.
const minimalTemplate = `id: xlens-engine-probe
info:
  name: xlens engine probe
  author: xlens
  severity: info
http:
  - method: GET
    path:
      - "{{BaseURL}}"
    matchers:
      - type: status
        status:
          - 200
`

func templateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "probe.yaml"), []byte(minimalTemplate), 0o644))
	return dir
}

// TestThreadSafeEngineBuilds guards the regression where every vuln_scan job
// failed with `create nuclei engine: "Option not supported in thread safe
// mode" chain="WithSandboxOptions"`: the thread-safe engine rejects
// WithSandboxOptions and WithProxy at construction, so sharedOpts must never
// include them.
func TestThreadSafeEngineBuilds(t *testing.T) {
	dir := templateDir(t)
	a := New(Config{TemplateDirs: []string{dir}, RestrictLocalNetwork: true}, nil)
	defer a.Close()

	eng, err := a.engineFor([]string{dir}, nil)
	require.NoError(t, err, "thread-safe engine must build for the no-proxy path")
	require.NotNil(t, eng)
}

// TestSingleEngineHonorsProxyAndSandbox proves the proxied / restricted path
// (which legitimately needs sandbox + proxy options) builds on the
// single-instance engine, where those options are supported.
func TestSingleEngineHonorsProxyAndSandbox(t *testing.T) {
	dir := templateDir(t)
	a := New(Config{TemplateDirs: []string{dir}, RestrictLocalNetwork: true}, nil)
	defer a.Close()

	eng, err := a.singleEngine(t.Context(), []string{dir}, "", nil, nil)
	require.NoError(t, err, "single-instance engine honors sandbox options")
	require.NotNil(t, eng)
	eng.Close()
}

// TestScanEmitsResults is the end-to-end guard: on the default (no-proxy,
// no-restriction) path a real thread-safe engine scans a live target and emits
// the matching finding. This is the behaviour that regressed to "all jobs
// failed" on the deployment.
func TestScanEmitsResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	dir := templateDir(t)
	a := New(Config{TemplateDirs: []string{dir}}, nil)
	defer a.Close()

	var got []capability.VulnResult
	err := a.Scan(t.Context(), capability.VulnScanQuery{Targets: []string{srv.URL}}, func(r capability.VulnResult) error {
		got = append(got, r)
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, got, "the status-200 template must match the local server")
	require.Equal(t, "xlens-engine-probe", got[0].TemplateID)
}
