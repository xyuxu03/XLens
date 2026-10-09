// Package capture embeds the proxify MITM machinery used by per-scan capture
// windows (ADR 0013): the traffic_capture executor drives engines through an
// ephemeral loopback MITM proxy and harvests observed exchanges. Transport-
// only — all PD types stay inside this package (see driver.go).
package capture

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	"github.com/projectdiscovery/martian/v3"

	"github.com/xyuxu/xlens/internal/capability"
)

var silenceOnce sync.Once

// silenceProxifyDialogs quiets proxify's banner/update dialogs (once per
// process). Called from the driver before constructing a proxy.
func silenceProxifyDialogs() {
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
}

// ensureCADir materializes the CA directory (LoadCerts hard-exits via
// gologger.Fatal when its write fails, so the directory must exist first).
func ensureCADir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create capture CA dir: %w", err)
	}
	return nil
}

// harvest is the shared MITM response hook (ADR 0012 §A / §B): it filters
// the proxy's own pages, CONNECT plumbing and non-HTTP schemes, then hands
// the observed pair to collect. selfHost is the listener address (its own
// traffic must not loop back into the collector).
func harvest(resp *http.Response, _ *martian.Context, selfHost string, collect func(capability.CapturedRequest)) error {
	req := resp.Request
	if req == nil || req.URL == nil || req.Host == "" {
		return nil
	}
	if strings.EqualFold(req.Host, "proxify") || strings.EqualFold(req.Host, selfHost) {
		return nil
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return nil
	}
	// CONNECT is the tunnel-establishment pseudo-request, not an endpoint;
	// the tunneled exchanges that follow are the real records.
	if req.Method == http.MethodConnect {
		return nil
	}
	collect(capability.CapturedRequest{
		Method:      req.Method,
		URL:         req.URL.String(),
		StatusCode:  resp.StatusCode,
		ContentType: resp.Header.Get("Content-Type"),
	})
	return nil
}
