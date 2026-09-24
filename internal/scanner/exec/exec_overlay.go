package exec

import (
	"strings"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// The wiring-time capability query carries the platform *config* defaults
// (engine.default_timeout, adapter concurrency). The per-scan execution policy
// (preset + stage override) is the authority for velocity and timeouts, so
// every executor overlays it onto the base query here. Only non-zero fields
// are applied — a capability missing from a preset (or the custom preset)
// keeps the safe config defaults rather than running unbounded.
//
// This closes the gap where the preset's resolve concurrency/timeout were
// silently ignored: jobs ran at the adapter default concurrency with the
// 15-minute engine default timeout, which made resolve look permanently
// stuck.

func applyResolveExecution(q *capability.ResolveQuery, e policy.ExecutionPolicy) {
	if e.Concurrency > 0 {
		q.Concurrency = e.Concurrency
	}
	if e.Timeout > 0 {
		q.Timeout = e.Timeout
	}
}

func applySubdomainExecution(q *capability.SubdomainQuery, e policy.ExecutionPolicy) {
	if e.Timeout > 0 {
		q.Timeout = e.Timeout
	}
}

func applyPortExecution(q *capability.PortScanQuery, e policy.ExecutionPolicy) {
	if e.PPS > 0 {
		q.Rate = e.PPS
	}
	if e.Timeout > 0 {
		q.Timeout = e.Timeout
	}
}

func applyHTTPExecution(q *capability.ProbeQuery, e policy.ExecutionPolicy) {
	if e.Concurrency > 0 {
		q.Threads = e.Concurrency
	}
	if e.Timeout > 0 {
		q.Timeout = e.Timeout
	}
}

func applyFingerprintExecution(q *capability.FingerprintQuery, e policy.ExecutionPolicy) {
	if e.Concurrency > 0 {
		q.Concurrency = e.Concurrency
	}
	if e.Timeout > 0 {
		q.Timeout = e.Timeout
	}
}

func applyTLSExecution(q *capability.TLSQuery, e policy.ExecutionPolicy) {
	if e.Concurrency > 0 {
		q.Concurrency = e.Concurrency
	}
	if e.Timeout > 0 {
		q.Timeout = e.Timeout
	}
}

func applyCrawlExecution(q *capability.CrawlQuery, e policy.ExecutionPolicy) {
	// QPS is the crawl's per-second request ceiling; the capability option
	// (rate_limit) wins when set, else the preset QPS, else the config default.
	if e.QPS > 0 && q.RateLimit == 0 {
		q.RateLimit = int(e.QPS)
	}
	if e.Timeout > 0 {
		q.Timeout = e.Timeout
	}
}

func applyVulnExecution(q *capability.VulnScanQuery, e policy.ExecutionPolicy) {
	if e.Timeout > 0 {
		q.Timeout = e.Timeout
	}
}

func applyGenerateExecution(q *capability.GeneratorQuery, e policy.ExecutionPolicy) {
	if e.BatchSize > 0 {
		q.Limit = e.BatchSize
	}
}

// authHeaders renders the job's auth material as a request-header map (Cookies
// folded into a Cookie header). Returns nil when there is nothing to apply.
func authHeaders(jp jobPolicy) map[string]string {
	if jp.Auth == nil || jp.Auth.Empty() {
		return nil
	}
	out := make(map[string]string, len(jp.Auth.Headers)+1)
	for k, v := range jp.Auth.Headers {
		if k = strings.TrimSpace(k); k != "" && strings.TrimSpace(v) != "" {
			out[k] = strings.TrimSpace(v)
		}
	}
	if c := strings.TrimSpace(jp.Auth.Cookies); c != "" {
		out["Cookie"] = c
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
