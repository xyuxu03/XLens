package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/rate"
	"github.com/xyuxu/xlens/internal/scanner/reduce"
)

// Runner executes a job's decoded inputs and emits findings.
type Runner func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error

// OutputStore persists strongly typed stage output records consumed by
// downstream stages.
type OutputStore interface {
	AppendStageOutput(ctx context.Context, o *model.StageOutput) (int64, error)
	// AppendStageOutputs persists a batch in one write. Implementations
	// must preserve order; seq values remain monotonic per stage.
	AppendStageOutputs(ctx context.Context, batch []*model.StageOutput) (int64, error)
}

// Executor adapts a Runner to model.Executor.
type Executor struct {
	capability string
	outputs    OutputStore
	// pendingFlush collects tail-batch flushers for every sink registered
	// by a job. A job can register multiple sinks (api_extract,
	// secret_extract, domain_extract) — each must be flushed independently
	// or its tail batch is silently dropped. Keyed by lease identity (see
	// flushKey); the value is the ordered list of flushers for that
	// execution.
	flushMu      sync.Mutex
	pendingFlush map[string][]func() error
	run          Runner
	rateCtl      *rate.Controller
	rateClass    rate.Class
}

// Capability returns the capability name.
func (e *Executor) Capability() string { return e.capability }

// WithOutputs enables stage output recording (downstream materialization).
func (e *Executor) WithOutputs(o OutputStore) *Executor { e.outputs = o; return e }

// Execute decodes the job inputs and runs the capability, then flushes any
// buffered stage outputs (the sink batches writes; a partial tail batch must
// still reach the store or downstream stages lose records).
func (e *Executor) Execute(ctx context.Context, job *model.Job, emit model.EmitFunc) error {
	var records []json.RawMessage
	if err := json.Unmarshal(job.Inputs, &records); err != nil {
		return fmt.Errorf("decode job inputs: %w", err)
	}
	err := e.run(ctx, job, records, emit)
	key := flushKey(job)
	e.flushMu.Lock()
	flushes := e.pendingFlush[key]
	delete(e.pendingFlush, key)
	e.flushMu.Unlock()
	// Flush every sink registered for this job in registration order. The
	// per-sink tail batch was held back by the sink callback; flushing only
	// the last-registered sink (the old single-flush bug) lost the other
	// sinks' final <256 records, including the common case where each sink
	// produced fewer than flushAt records.
	for _, flush := range flushes {
		if ferr := flush(); err == nil {
			err = ferr
		}
	}
	return err
}

// flushKey scopes tail-flush state to one lease identity. Two attempts of the
// same job can overlap when a lease expires and the job is requeued while the
// old attempt is still running; keying by job ID alone let one attempt drain
// (and delete) the other's emitter, dropping its tail batch. Callers without a
// lease token (unit tests, direct executor use) keep the job-ID behavior.
func flushKey(job *model.Job) string {
	if job.LeaseToken == "" {
		return job.ID
	}
	return job.ID + "\x00" + job.LeaseToken
}

// sink returns a capability-style callback that records the typed output
// records (for downstream stages) and reduces the result into findings.
//
// Stage outputs are buffered and flushed in batches: high-volume capabilities
// (generate emits tens of thousands of brute candidates) previously paid one
// SQLite auto-commit INSERT per record, turning a sub-second generation into
// an hour-long job and starving the scan tail.
//
// sinkIndex partitions the per-job producer sequence space so multiple sinks
// registered by one job (api_extract + secret_extract + domain_extract) never
// collide on the (job_id, producer_seq) idempotency key: each sink owns a
// 1<<40-wide window starting at sinkIndex<<40.
func (e *Executor) sink(ctx context.Context, job *model.Job, capName string, sinkIndex int, emit model.EmitFunc) (func(result any) error, error) {
	red, ok := reduce.For(capName)
	if !ok {
		return nil, fmt.Errorf("no reducer registered for capability %q", capName)
	}
	const flushAt = 256
	// Offset this sink's producer sequence into a non-overlapping window.
	// A job with <2^40 records per sink is unrealistic; the offset keeps
	// (job_id, producer_seq) globally unique across sinks of the same job,
	// matching the DB unique index added in 0031_scan_integrity.sql.
	producerBase := int64(sinkIndex) << 40
	var (
		buf         = make([]*model.StageOutput, 0, flushAt)
		flush       func() error
		producerSeq int64
		toRecs      = func(result any) []*model.StageOutput {
			out := make([]*model.StageOutput, 0)
			for _, rec := range toRecords(capName, result) {
				producerSeq++
				out = append(out, &model.StageOutput{
					StageID:     job.StageID,
					ScanID:      job.ScanID,
					JobID:       job.ID,
					Attempt:     job.Attempt,
					ProducerSeq: producerBase + producerSeq,
					LeaseToken:  job.LeaseToken,
					Record:      rec,
					CreatedAt:   time.Now(),
				})
			}
			return out
		}
	)
	flush = func() error {
		if len(buf) == 0 {
			return nil
		}
		batch := buf
		buf = make([]*model.StageOutput, 0, flushAt)
		if e.outputs == nil {
			return nil
		}
		if _, err := e.outputs.AppendStageOutputs(ctx, batch); err != nil {
			return err
		}
		return nil
	}
	// Execute flushes the tail batch after run() returns. The flusher is
	// stored per lease identity as an ordered list because one job may
	// register multiple sinks (api_extract, secret_extract, domain_extract)
	// — each carries its own tail batch and must be flushed independently.
	key := flushKey(job)
	e.flushMu.Lock()
	if e.pendingFlush == nil {
		e.pendingFlush = make(map[string][]func() error)
	}
	e.pendingFlush[key] = append(e.pendingFlush[key], flush)
	e.flushMu.Unlock()
	return func(result any) error {
		if e.outputs != nil {
			buf = append(buf, toRecs(result)...)
			if len(buf) >= flushAt {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		for _, f := range red(result) {
			if err := emit(ctx, f); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

func decode[T any](records []json.RawMessage) ([]T, error) {
	out := make([]T, 0, len(records))
	for _, raw := range records {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// jobPolicy is the flat per-stage policy snapshot: execution fields (velocity
// + proxy) inline, the capability options object under "capability" and the
// scan-side enforcement payload under "enforcement" (ADR 0008, audit P0-1/2).
type jobPolicy struct {
	policy.ExecutionPolicy
	Capability  json.RawMessage     `json:"capability,omitempty"`
	Enforcement *policy.Enforcement `json:"enforcement,omitempty"`
	Auth        *policy.AuthOptions `json:"auth,omitempty"`
}

// policyOf decodes the snapshot. A corrupt snapshot is a hard error: silently
// falling back to an empty policy would run the job with a relaxed enforcement
// boundary (audit P0-4), so callers fail the job instead.
func policyOf(job *model.Job) (jobPolicy, error) {
	var jp jobPolicy
	if len(job.Policy) > 0 {
		if err := json.Unmarshal(job.Policy, &jp); err != nil {
			return jobPolicy{}, fmt.Errorf("decode job policy snapshot: %w", err)
		}
	}
	return jp, nil
}

// JobTimeout returns the per-job wall-clock execution deadline derived from
// the job's policy snapshot (ADR 0008): the capability's execution timeout
// with headroom for a full batch, floored at 2 minutes and capped at 1 hour.
// It bounds stuck executors — a hung engine call cannot hold its lease and
// starve the stage forever (heartbeat renewal otherwise never stops).
// DefaultJobTimeout is the fallback per-job wall-clock deadline when the
// policy snapshot carries no capability timeout (the capability is absent from
// the curated preset, or the scan uses the custom preset). Without it the
// worker ran the job with a plain WithCancel and the heartbeat renewed the
// lease forever, so a hung executor stalled its stage permanently.
const DefaultJobTimeout = 15 * time.Minute

func JobTimeout(job *model.Job) time.Duration {
	jp, err := policyOf(job)
	if err != nil {
		// Corrupt snapshot: the executor fails the job fast, no deadline needed.
		return 0
	}
	t := jp.Timeout
	if t <= 0 {
		t = DefaultJobTimeout
	}
	d := 4 * t
	if d < 2*time.Minute {
		d = 2 * time.Minute
	}
	if d > time.Hour {
		d = time.Hour
	}
	return d
}

// capOpts decodes the per-scan capability options from the snapshot.
func capOpts[T any](jp jobPolicy) (T, error) {
	var v T
	if len(jp.Capability) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(jp.Capability, &v); err != nil {
		return v, fmt.Errorf("decode capability options: %w", err)
	}
	return v, nil
}

// Resolve builds an Executor for the resolve capability.
func Resolve(r capability.DomainResolver, base capability.ResolveQuery) *Executor {
	e := &Executor{capability: "resolve"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		names, err := decode[model.ResolveName](records)
		if err != nil {
			return err
		}
		hosts := make([]string, 0, len(names))
		for _, n := range names {
			if n.Name != "" {
				hosts = append(hosts, n.Name)
			}
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		if o, oerr := capOpts[policy.DNSOptions](jp); oerr != nil {
			return oerr
		} else {
			query = overlayDNSOptions(base, o)
			applyResolveExecution(&query, jp.ExecutionPolicy)
		}
		g := guardOf(jp.Enforcement)
		hosts = g.filterHosts(hosts)
		if len(hosts) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "resolve", 0, emit)
		if err != nil {
			return err
		}
		q := query
		q.Names = q.Names[:0]
		q.Names = append(q.Names, hosts...)
		return r.Resolve(ctx, q, func(res capability.ResolveResult) error { return em(res) })
	}
	return e
}

// Subdomain builds an Executor for the subdomain capability.
func Subdomain(en capability.SubdomainEnumerator, base capability.SubdomainQuery) *Executor {
	e := &Executor{capability: "subdomain"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.Target](records)
		if err != nil {
			return err
		}
		hosts := make([]string, 0, len(targets))
		for _, t := range targets {
			if t.Value != "" {
				hosts = append(hosts, t.Value)
			}
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		if o, oerr := capOpts[policy.SubdomainOptions](jp); oerr != nil {
			return oerr
		} else {
			query = overlaySubdomainOptions(base, o)
			applySubdomainExecution(&query, jp.ExecutionPolicy)
		}
		g := guardOf(jp.Enforcement)
		hosts = g.filterHosts(hosts)
		if len(hosts) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "subdomain", 0, emit)
		if err != nil {
			return err
		}
		for _, h := range hosts {
			q := query
			q.Domain = h
			q.Proxy = jp.ProxyURL
			if err := en.Enumerate(ctx, q, func(s capability.Subdomain) error { return em(s) }); err != nil {
				return err
			}
		}
		return nil
	}
	return e
}

// Port builds an Executor for the port_scan capability.
func Port(s capability.PortScanner, base capability.PortScanQuery) *Executor {
	e := &Executor{capability: "port_scan"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.PortTarget](records)
		if err != nil {
			return err
		}
		hosts := make([]string, 0, len(targets))
		// namesByIP joins scan results back to the DNS names the scan
		// targets resolved from: a bare-IP port result is worthless for
		// probe/TLS without the name (no SNI/Host header).
		namesByIP := make(map[string][]string)
		for _, t := range targets {
			if t.Host != "" {
				hosts = append(hosts, t.Host)
			}
			if t.Name != "" && t.Host != "" && net.ParseIP(t.Host) != nil {
				namesByIP[t.Host] = append(namesByIP[t.Host], t.Name)
			}
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		if o, oerr := capOpts[policy.PortOptions](jp); oerr != nil {
			return oerr
		} else {
			query = overlayPortOptions(base, o)
			applyPortExecution(&query, jp.ExecutionPolicy)
		}
		g := guardOf(jp.Enforcement)
		hosts = g.filterHosts(hosts)
		if len(hosts) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "port_scan", 0, emit)
		if err != nil {
			return err
		}
		q := query
		q.Proxy = jp.ProxyURL
		q.Targets = q.Targets[:0]
		q.Targets = append(q.Targets, hosts...)
		return s.Scan(ContextWithGuard(ctx, jp.Enforcement, jp.ProxyURL), q, func(res capability.PortResult) error {
			// Fan out one record per known name sharing this IP so every
			// name-vhost gets probed with its own SNI/Host header.
			if names := namesByIP[res.IP]; len(names) > 0 && res.Host == "" {
				for _, name := range names {
					nr := res
					nr.Host = name
					if err := em(nr); err != nil {
						return err
					}
				}
				return nil
			}
			return em(res)
		})
	}
	return e
}

// HTTP builds an Executor for the http_probe capability.
func HTTP(p capability.HTTPProber, base capability.ProbeQuery) *Executor {
	e := &Executor{capability: "http_probe"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.ProbeTarget](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		if o, oerr := capOpts[policy.HTTPOptions](jp); oerr != nil {
			return oerr
		} else {
			query = overlayHTTPOptions(base, o)
			applyHTTPExecution(&query, jp.ExecutionPolicy)
		}
		g := guardOf(jp.Enforcement)
		allowed := make([]model.ProbeTarget, 0, len(targets))
		// Throttle by hostname, not by full URL: every path on one host must
		// share that host's bucket (per-host and per-group limits are
		// host-scoped). Passing t.URL made groupOf derive one group per path,
		// silently defeating both limits.
		thosts := make([]string, 0, len(targets))
		for _, t := range targets {
			if t.URL == "" || !g.hostAllowed(t.URL) {
				continue
			}
			allowed = append(allowed, t)
			if h := urlHost(t.URL); h != "" {
				thosts = append(thosts, h)
			}
		}
		if len(allowed) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, thosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "http_probe", 0, emit)
		if err != nil {
			return err
		}
		q := query
		gp, gpRelease, err := guardProxyURL(g, jp.ProxyURL)
		if err != nil {
			return err
		}
		defer gpRelease()
		q.Proxy = gp
		if h := authHeaders(jp); h != nil {
			q.Headers = h // project/scan auth wins over capability-level headers
		}
		q.Targets = q.Targets[:0]
		for _, t := range allowed {
			q.Targets = append(q.Targets, t.URL)
		}
		return p.Probe(ctx, q, func(res capability.ProbeResult) error { return em(res) })
	}
	return e
}

// Fingerprint builds an Executor for the service_fingerprint capability:
// open port records are fingerprinted into non-HTTP service assets. Terminal
// capability — no stage output records (toRecords returns nil).
func Fingerprint(fp capability.ServiceFingerprinter, base capability.FingerprintQuery) *Executor {
	e := &Executor{capability: "service_fingerprint"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		ports, err := decode[model.PortRecord](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		// The capability has no per-scan option object yet; velocity and
		// timeouts still come from the execution policy (see exec_overlay.go).
		applyFingerprintExecution(&query, jp.ExecutionPolicy)
		g := guardOf(jp.Enforcement)
		q := query
		q.Targets = q.Targets[:0]
		hosts := make([]string, 0, len(ports))
		for _, p := range ports {
			if p.IP == "" || p.Port <= 0 {
				continue
			}
			// The engine identifies TCP services (its UDP path is a separate
			// entry point); non-TCP records are out of scope here.
			if p.Proto != "" && p.Proto != "tcp" {
				continue
			}
			target := net.JoinHostPort(p.IP, strconv.Itoa(p.Port))
			if !g.hostAllowed(target) {
				continue
			}
			q.Targets = append(q.Targets, target)
			hosts = append(hosts, p.IP)
		}
		if len(q.Targets) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "service_fingerprint", 0, emit)
		if err != nil {
			return err
		}
		q.Proxy = jp.ProxyURL
		return fp.Fingerprint(ContextWithGuard(ctx, jp.Enforcement, jp.ProxyURL), q, func(res capability.FingerprintResult) error { return em(res) })
	}
	return e
}

// TLS builds an Executor for the tls_inspect capability.
func TLS(ti capability.TLSInspector, base capability.TLSQuery) *Executor {
	e := &Executor{capability: "tls_inspect"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		hostsIn, err := decode[model.TLSHost](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		if o, oerr := capOpts[policy.TLSOptions](jp); oerr != nil {
			return oerr
		} else {
			query = overlayTLSOptions(base, o)
			applyTLSExecution(&query, jp.ExecutionPolicy)
		}
		g := guardOf(jp.Enforcement)
		q := query
		q.Hosts = q.Hosts[:0]
		hostList := make([]string, 0, len(hostsIn))
		for _, h := range hostsIn {
			if h.Host == "" {
				continue
			}
			var target string
			if h.Port > 0 {
				target = fmt.Sprintf("%s:%d", h.Host, h.Port)
			} else {
				target = h.Host
			}
			if !g.hostAllowed(target) {
				continue
			}
			q.Hosts = append(q.Hosts, target)
			hostList = append(hostList, h.Host)
		}
		if len(hostList) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hostList); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "tls_inspect", 0, emit)
		if err != nil {
			return err
		}
		return ti.Inspect(ContextWithGuard(ctx, jp.Enforcement, jp.ProxyURL), q, func(res capability.TLSResult) error { return em(res) })
	}
	return e
}

// Crawl builds an Executor for the standard katana crawl capability.
func Crawl(c capability.WebCrawler, base capability.CrawlQuery) *Executor {
	return crawlWithCapability("crawl", c, base)
}

// RuntimeCrawl builds the browser-backed crawler. It shares the typed crawl
// reducer but keeps a distinct capability for coverage and deployment gating.
func RuntimeCrawl(c capability.WebCrawler, base capability.CrawlQuery) *Executor {
	return crawlWithCapability("runtime_crawl", c, base)
}

func crawlWithCapability(name string, c capability.WebCrawler, base capability.CrawlQuery) *Executor {
	e := &Executor{capability: name}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		roots, err := decode[model.CrawlRoot](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		if o, oerr := capOpts[policy.CrawlOptions](jp); oerr != nil {
			return oerr
		} else {
			query = overlayCrawlOptions(base, o)
			applyCrawlExecution(&query, jp.ExecutionPolicy)
		}
		g := guardOf(jp.Enforcement)
		hosts := make([]string, 0, len(roots))
		allowed := make([]model.CrawlRoot, 0, len(roots))
		for _, r := range roots {
			if r.URL == "" || !g.hostAllowed(r.URL) {
				continue
			}
			allowed = append(allowed, r)
			if h := urlHost(r.URL); h != "" {
				hosts = append(hosts, h)
			}
		}
		if len(allowed) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, name, 0, emit)
		if err != nil {
			return err
		}
		gp, gpRelease, err := guardProxyURL(g, jp.ProxyURL)
		if err != nil {
			return err
		}
		defer gpRelease()
		ah := authHeaders(jp)
		// Do not apply the vuln/fuzz catch-all prefilter to crawling. CDN and
		// WAF challenge pages commonly look identical for random paths, but
		// the root document, robots.txt, sitemap and real links still contain
		// valid endpoints. Katana remains scope- and rate-limited, and its
		// extracted links are verified downstream instead of dropping the
		// entire origin before it can read anything.
		for _, root := range allowed {
			q := query
			q.Root = root.URL
			q.Proxy = gp
			q.Headers = ah
			if err := c.Crawl(ctx, q, func(res capability.CrawlResult) error { return em(res) }); err != nil {
				return err
			}
		}
		return nil
	}
	return e
}

// VulnScan builds an Executor for the vuln_scan capability.
func VulnScan(s capability.VulnerabilityScanner, base capability.VulnScanQuery) *Executor {
	e := &Executor{capability: "vuln_scan"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.VulnTarget](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		if o, oerr := capOpts[policy.VulnOptions](jp); oerr != nil {
			return oerr
		} else {
			query = overlayVulnOptions(base, o)
			applyVulnExecution(&query, jp.ExecutionPolicy)
		}
		g := guardOf(jp.Enforcement)
		hosts := make([]string, 0, len(targets))
		q := query
		q.Targets = q.Targets[:0]
		for _, t := range targets {
			if t.Target == "" || !g.hostAllowed(t.Target) {
				continue
			}
			q.Targets = append(q.Targets, t.Target)
			if h := urlHost(t.Target); h != "" {
				hosts = append(hosts, h)
			} else {
				hosts = append(hosts, t.Target)
			}
		}
		if len(q.Targets) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "vuln_scan", 0, emit)
		if err != nil {
			return err
		}
		gp, gpRelease, err := guardProxyURL(g, jp.ProxyURL)
		if err != nil {
			return err
		}
		defer gpRelease()
		q.Proxy = gp
		q.Headers = authHeaders(jp)

		// WAF / catch-all suppression (aggressive, user-opted-in): drop
		// origins that return an identical response for two random paths
		// before sending them to nuclei. Shared with Fuzz/Crawl via
		// dropCatchAllRoots. See waf.go for the rationale (iFlySec/Herald
		// produced 10k+ fake findings on one real target).
		q.Targets = dropCatchAllRoots(ctx, q.Targets, gp, q.Headers, jp.Timeout)
		if len(q.Targets) == 0 {
			return nil
		}
		return s.Scan(ctx, q, func(res capability.VulnResult) error { return em(res) })
	}
	return e
}

// vulnTargetOrigin reduces a vuln target URL to its scheme://host[:port]
// origin (the catch-all probe is per-origin, not per-path).
func vulnTargetOrigin(t string) string {
	u, err := url.Parse(t)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// dropCatchAllRoots filters out catch-all (WAF/stub) origins from a list of
// root URLs. Shared by Fuzz and VulnScan: a WAF that returns an identical
// page for every path otherwise produces thousands of fake endpoints and
// vulnerability matches. Crawl deliberately does not use this prefilter.
//
// probeTimeout is capped to 3s; results are cached per origin within this
// call (one call = one job, so the cache is job-scoped, not cross-scan).
func dropCatchAllRoots(ctx context.Context, urls []string, proxy string, headers map[string]string, timeout time.Duration) []string {
	probeTimeout := timeout
	if probeTimeout <= 0 || probeTimeout > 3*time.Second {
		probeTimeout = 3 * time.Second
	}
	if os.Getenv("XLENS_WAF_PROBE") == "off" {
		return urls
	}
	originCache := map[string]bool{}
	out := make([]string, 0, len(urls))
	// One client (and transport) per sweep: origins share the connection
	// pool, and the idle connections are released when the sweep returns.
	var client *http.Client
	defer func() {
		if client != nil {
			client.CloseIdleConnections()
		}
	}()
	for _, u := range urls {
		origin := vulnTargetOrigin(u)
		if origin == "" {
			out = append(out, u)
			continue
		}
		drop, cached := originCache[origin]
		if !cached {
			if client == nil {
				client = newProbeClient(proxy, probeTimeout)
			}
			drop = probeCatchAll(ctx, client, origin, headers)
			originCache[origin] = drop
		}
		if !drop {
			out = append(out, u)
		}
	}
	return out
}

// ASN builds an Executor for the asn_resolve capability: each IPTarget is
// resolved to its ASN record; prefixes are emitted as CIDRTarget records.
func ASN(r capability.ASNResolver) *Executor {
	e := &Executor{capability: "asn_resolve"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.IPTarget](records)
		if err != nil {
			return err
		}
		hosts := make([]string, 0, len(targets))
		for _, t := range targets {
			if t.IP != "" {
				hosts = append(hosts, t.IP)
			}
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "asn_resolve", 0, emit)
		if err != nil {
			return err
		}
		for _, t := range targets {
			if t.IP == "" {
				continue
			}
			rec, err := r.ResolveIP(ctx, t.IP)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				continue
			}
			if err := em(*rec); err != nil {
				return err
			}
		}
		return nil
	}
	return e
}

// Generate builds an Executor for the generate capability: candidates are
// stage outputs only (unverified until the resolve stage runs), so the
// generate reducer emits no findings.
func Generate(g capability.SubdomainGenerator, base capability.GeneratorQuery) *Executor {
	e := &Executor{capability: "generate"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		names, err := decode[model.ResolveName](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		// The bruteforce option subtree is still validated (unknown keys are
		// rejected); the words themselves come from the platform dictionary
		// via the adapter wrapper, not from the per-scan options.
		if _, oerr := capOpts[policy.BruteforceOptions](jp); oerr != nil {
			return oerr
		}
		applyGenerateExecution(&query, jp.ExecutionPolicy)
		hosts := make([]string, 0, len(names))
		q := query
		q.Samples = q.Samples[:0]
		for _, n := range names {
			if n.Name != "" {
				q.Samples = append(q.Samples, n.Name)
				hosts = append(hosts, n.Name)
			}
		}
		// ARL-style high-frequency prefix extraction (P1-3): when the
		// operator has not supplied an explicit wordlist, derive extra
		// bruteforce words from the first label of already-discovered
		// subdomains (e.g. api.dev.example.com → "dev"). The top-N most
		// common labels are added to the alterx payloads, so discovered
		// patterns like "dev", "sit", "uat" propagate to sibling domains.
		if len(q.Words) == 0 {
			q.Words = highFreqPrefixes(q.Samples, 50)
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "generate", 0, emit)
		if err != nil {
			return err
		}
		return g.Generate(ctx, q, func(candidate string) error { return em(candidate) })
	}
	return e
}

// highFreqPrefixes extracts the most common first-level labels from a set of
// subdomain names (ARL AltDNS._fetch_domains approach). For "api.dev.example.com"
// it extracts "api" (the first label). Returns the top-N labels, lowercased and
// deduped. This is only used when the operator hasn't set an explicit wordlist.
func highFreqPrefixes(samples []string, topN int) []string {
	counts := make(map[string]int)
	for _, s := range samples {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			continue
		}
		// Take the first label (before the first dot).
		dot := strings.IndexByte(s, '.')
		if dot <= 0 {
			continue
		}
		label := s[:dot]
		if len(label) < 2 || len(label) > 20 {
			continue // skip single-char and absurdly long labels
		}
		counts[label]++
	}
	if len(counts) == 0 {
		return nil
	}
	// Sort by frequency descending, take top-N.
	type kv struct {
		k string
		v int
	}
	sorted := make([]kv, 0, len(counts))
	for k, v := range counts {
		sorted = append(sorted, kv{k, v})
	}
	// Simple selection of top-N by frequency (avoiding sort.Slice for
	// determinism — sort by freq desc then name asc).
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			if sorted[j].v > sorted[i].v || (sorted[j].v == sorted[i].v && sorted[j].k < sorted[i].k) {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}
	if topN > len(sorted) {
		topN = len(sorted)
	}
	out := make([]string, 0, topN)
	for i := 0; i < topN; i++ {
		out = append(out, sorted[i].k)
	}
	return out
}

// APIExtract builds an Executor for the api_extract capability (M6): crawl
// records are mined by the extractor registry; origins are derived from the
// record URLs for spec probing. Secrets ride the same stage through a second
// sink (capability "secret_extract") so both products share one fetch pass.
const maxExtractSites = 200

func APIExtract(x capability.APIExtractor, base capability.ExtractQuery) *Executor {
	e := &Executor{capability: "api_extract"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		crawled, err := decode[model.CrawlRecord](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		if err != nil {
			return err
		}
		o, oerr := capOpts[policy.ExtractOptions](jp)
		if oerr != nil {
			return oerr
		}
		// Explicit snapshot bools (true AND false) override the wired base —
		// the recon recipes pin {"secrets": false} on the api stage.
		query := overlayExtractOptions(base, o, jp.Capability)
		g := guardOf(jp.Enforcement)
		q := query
		q.Records = q.Records[:0]
		q.Origins = q.Origins[:0]
		seenOrigin := map[string]bool{}
		seenSite := map[string]bool{}
		eligibleSites := 0
		var hosts []string
		for _, r := range crawled {
			if r.URL == "" {
				continue
			}
			forms := make([]capability.CrawlForm, 0, len(r.Forms))
			for _, form := range r.Forms {
				forms = append(forms, capability.CrawlForm{
					Method: form.Method, Action: form.Action, Enctype: form.Enctype, Parameters: form.Parameters,
				})
			}
			q.Records = append(q.Records, capability.ExtractRecord{
				URL: r.URL, Method: r.Method, StatusCode: r.StatusCode, Forms: forms,
			})
			if origin, err := asset.NormalizeOrigin(r.URL); err == nil && !seenOrigin[origin] && g.hostAllowed(origin) {
				seenOrigin[origin] = true
				q.Origins = append(q.Origins, origin)
			}
			// Direct site discovery roots: page-like URLs (not JS/CSS/images)
			// are fetched by the extractor even when crawl records are sparse.
			// This keeps JS/API coverage independent of the crawl stage. Cap
			// the roots so a 2000-page crawl cannot turn one job into 2000
			// extra page fetches; dropped roots are Warn-logged (unique
			// count only), never silent.
			if site := pageLikeURL(r.URL); site != "" && g.hostAllowed(site) && !seenSite[site] {
				seenSite[site] = true
				eligibleSites++
				if len(q.Sites) < maxExtractSites {
					q.Sites = append(q.Sites, site)
				}
			}
			if h := urlHost(r.URL); h != "" {
				hosts = append(hosts, h)
			}
		}
		warnTruncated("api_extract", job, len(q.Sites), eligibleSites)
		if len(q.Records) == 0 && len(q.Sites) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "api_extract", 0, emit)
		if err != nil {
			return err
		}
		emSecret, err := e.sink(ctx, job, "secret_extract", 1, emit)
		if err != nil {
			return err
		}
		// Domain harvesting sink (P2-1): mined subdomains from JS bodies
		// are emitted as "domain_extract" records; a pipeline converter
		// feeds them back to the resolve stage (feedback edge).
		emDomain, err := e.sink(ctx, job, "domain_extract", 2, emit)
		if err != nil {
			return err
		}
		gp, gpRelease, err := guardProxyURL(g, jp.ProxyURL)
		if err != nil {
			return err
		}
		defer gpRelease()
		q.Proxy = gp
		// Authenticated extraction (批次 A1): the project/scan auth material
		// rides the fetches so session-protected OpenAPI/GraphQL documents
		// are reachable — same injection as http_probe/crawl/vuln_scan.
		q.Headers = authHeaders(jp)
		// Bound the unbounded spec-fetch loop by the stage budget: api_extract
		// issues one fetch per spec path × origin with a per-request timeout but
		// no total budget, so a large/noisy crawl (e.g. http://ip:22 egress-
		// proxy 502 artifacts that each stall the full request timeout) can run
		// for minutes past the stage timeout — the worker's job kill is 4× the
		// stage budget, so without this the operator's timeout is decoration. A
		// deadline from OUR budget (parent ctx still alive) is partial success:
		// findings already emitted stay, and the worker must not retry a job
		// that did its best inside budget.
		extractCtx, cancel := context.WithTimeout(ctx, jp.Timeout)
		defer cancel()
		err = x.Extract(extractCtx, q, func(res capability.ExtractCandidate) error { return em(res) },
			func(res capability.SecretResult) error { return emSecret(res) },
			func(res capability.DomainResult) error { return emDomain(res) },
			func(res capability.JSDocumentResult) error { return em(res) })
		if err != nil && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return nil
		}
		return err
	}
	return e
}

// warnTruncated reports a per-job target bound that actually dropped scan
// surface: a silent cap lets an operator read "10 failed findings" off a
// full result while the job never touched 300 more targets. The warning
// carries scan/stage/job identity and counts only — never target URLs or
// (for sensitive_scan) any body content.
func warnTruncated(capabilityName string, job *model.Job, kept, eligible int) {
	if eligible <= kept {
		return
	}
	slog.Warn("job targets truncated by per-job bound",
		"capability", capabilityName,
		"scan", job.ScanID,
		"stage", job.StageID,
		"job", job.ID,
		"kept", kept,
		"dropped", eligible-kept,
		"action", "split the batch into smaller jobs to cover the dropped targets",
	)
}

func urlHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Hostname()
}

// pageLikeURL returns the URL when it looks like an HTML page (no static
// asset suffix). JS/CSS/images are skip: DiscoverSiteRecords would only fetch
// and discard them.
func pageLikeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	p := strings.ToLower(u.Path)
	for _, ext := range []string{
		".js", ".mjs", ".css", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".ico",
		".woff", ".woff2", ".ttf", ".eot", ".map", ".pdf", ".zip", ".gz",
		".mp4", ".webm", ".webp", ".avif", ".xml", ".txt",
	} {
		if strings.HasSuffix(p, ext) {
			return ""
		}
	}
	u.Fragment = ""
	return u.String()
}

// Fuzz builds an Executor for the fuzz capability (in-process directory/content
// fuzzing). It decodes FuzzRoot records (live web origins from http_probe),
// applies per-scan FuzzOptions over the platform defaults, guard-filters by
// scope, throttles, routes through the guard proxy, and calls the fuzzer per
// root. Results reduce to endpoint/url findings (candidate confidence).
func Fuzz(f capability.WebFuzzer, base capability.FuzzQuery) *Executor {
	e := &Executor{capability: "fuzz"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		roots, err := decode[model.FuzzRoot](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		query := base
		if err != nil {
			return err
		}
		if o, oerr := capOpts[policy.FuzzOptions](jp); oerr != nil {
			return oerr
		} else {
			query = overlayFuzzOptions(base, o)
			applyFuzzExecution(&query, jp.ExecutionPolicy)
		}
		g := guardOf(jp.Enforcement)
		hosts := make([]string, 0, len(roots))
		allowed := make([]model.FuzzRoot, 0, len(roots))
		for _, r := range roots {
			if r.URL == "" || !g.hostAllowed(r.URL) {
				continue
			}
			allowed = append(allowed, r)
			if h := urlHost(r.URL); h != "" {
				hosts = append(hosts, h)
			}
		}
		if len(allowed) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "fuzz", 0, emit)
		if err != nil {
			return err
		}
		gp, gpRelease, err := guardProxyURL(g, jp.ProxyURL)
		if err != nil {
			return err
		}
		defer gpRelease()
		ah := authHeaders(jp)
		// Collect roots into the query batch; the in-process fuzzer runs one
		// worker pool per root, bounded by the job context.
		rootURLs := make([]string, 0, len(allowed))
		for _, r := range allowed {
			rootURLs = append(rootURLs, r.URL)
		}
		// WAF / catch-all suppression: a WAF returning an identical page for
		// every path would make the fuzzer "discover" thousands of fake
		// endpoints. Drop catch-all origins before fuzzing.
		rootURLs = dropCatchAllRoots(ctx, rootURLs, gp, ah, jp.Timeout)
		if len(rootURLs) == 0 {
			return nil
		}
		q := query
		q.Roots = rootURLs
		q.Proxy = gp
		q.Headers = ah
		return f.Fuzz(ctx, q, func(res capability.FuzzResult) error { return em(res) })
	}
	return e
}

// overlayFuzzOptions merges per-scan FuzzOptions onto the platform-default
// base query (non-zero values win — the standard overlay discipline). The
// wordlist is not an overlay: the dictionary adapter injects the platform
// "web-dir" dictionary.
func overlayFuzzOptions(base capability.FuzzQuery, o policy.FuzzOptions) capability.FuzzQuery {
	if o.Extensions != "" {
		base.Extensions = o.Extensions
	}
	if o.Threads > 0 {
		base.Rate = o.Threads
	}
	if o.MaxTimeSec > 0 {
		base.MaxTime = time.Duration(o.MaxTimeSec) * time.Second
	}
	return base
}

// applyFuzzExecution applies the per-capability execution policy onto the fuzz
// query (timeout + rate/concurrency from the velocity preset).
func applyFuzzExecution(q *capability.FuzzQuery, ex policy.ExecutionPolicy) {
	if ex.Timeout > 0 {
		q.Timeout = ex.Timeout
	}
	if ex.Concurrency > 0 && q.Rate <= 0 {
		q.Rate = ex.Concurrency
	}
}
