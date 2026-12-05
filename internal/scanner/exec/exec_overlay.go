package exec

import (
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

// applyBruteExecution applies the per-capability execution policy onto the
// brute query: velocity + timeout from the velocity preset (the weak-password
// dictionary and cautious engine presets are platform-side, not per-scan).
func applyBruteExecution(q *capability.BruteQuery, e policy.ExecutionPolicy) {
	if e.Concurrency > 0 {
		q.Threads = e.Concurrency
	}
	if e.Timeout > 0 {
		q.Timeout = e.Timeout
	}
	if e.QPS > 0 && q.RateLimit <= 0 {
		q.RateLimit = e.QPS
	}
}

// authHeaders renders the job's auth material as a request-header map (Cookies
// folded into a Cookie header). Returns nil when there is nothing to apply.
func authHeaders(jp jobPolicy) map[string]string {
	if jp.Auth == nil {
		return nil
	}
	return HeadersFromAuth(*jp.Auth)
}
