package nuclei

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/projectdiscovery/gologger"
	"github.com/projectdiscovery/gologger/levels"
	nucleilib "github.com/projectdiscovery/nuclei/v3/lib"
	"github.com/projectdiscovery/nuclei/v3/pkg/output"

	_ "github.com/xyuxu/xlens/internal/adapter/nuclei/preinit"

	"github.com/xyuxu/xlens/internal/capability"
)

type Config struct {
	TemplateDirs         []string
	Severities           string
	Tags                 []string
	TemplateThreads      int
	HostThreads          int
	Timeout              time.Duration
	RestrictLocalNetwork bool
	// DefaultTemplateRoot is used when neither the job nor the adapter config
	// supplies directories (templates uploaded after boot).
	DefaultTemplateRoot string
}

// Adapter pools one ThreadSafeNucleiEngine per template-directory set. The
// engine loads templates once (the shared parser cache makes subsequent
// filtered loads cheap) and ExecuteNucleiWithOptsCtx runs per-job targets
// concurrently against it, so the 13k-template reload per job is eliminated
// (architecture §12.3).
type Adapter struct {
	cfg  Config
	log  *slog.Logger
	mu   sync.Mutex
	engs map[string]*nucleilib.ThreadSafeNucleiEngine
	// Note: httpx/naabu-style runners bake per-job targets into construction
	// and are therefore NOT pooled; nuclei is the pathological case.
}

var silenceOnce sync.Once

func New(cfg Config, log *slog.Logger) *Adapter {
	if cfg.TemplateThreads <= 0 {
		cfg.TemplateThreads = 25
	}
	if cfg.HostThreads <= 0 {
		cfg.HostThreads = 10
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 20 * time.Minute
	}
	if log == nil {
		log = slog.Default()
	}
	silenceOnce.Do(func() {
		gologger.DefaultLogger.SetMaxLevel(levels.LevelError)
	})
	return &Adapter{cfg: cfg, log: log, engs: map[string]*nucleilib.ThreadSafeNucleiEngine{}}
}

// Close releases all pooled engines. Call at shutdown.
func (a *Adapter) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, e := range a.engs {
		e.Close()
		delete(a.engs, k)
	}
}

// sharedOpts builds the option set both engine modes accept. Sandbox and
// proxy are deliberately NOT here: the thread-safe engine rejects
// WithSandboxOptions and WithProxy outright (ErrOptionsNotSupported), which
// used to fail every vuln_scan job — those options are added by singleEngine
// only.
func (a *Adapter) sharedOpts(dirs []string, filters *nucleilib.TemplateFilters) []nucleilib.NucleiSDKOptions {
	opts := []nucleilib.NucleiSDKOptions{
		nucleilib.WithTemplatesOrWorkflows(nucleilib.TemplateSources{Templates: dirs}),
		nucleilib.DisableUpdateCheck(),
		nucleilib.WithConcurrency(nucleilib.Concurrency{
			TemplateConcurrency:           a.cfg.TemplateThreads,
			HostConcurrency:               a.cfg.HostThreads,
			HeadlessHostConcurrency:       1,
			HeadlessTemplateConcurrency:   1,
			JavascriptTemplateConcurrency: 5,
			TemplatePayloadConcurrency:    10,
			ProbeConcurrency:              5,
		}),
	}
	if filters != nil {
		opts = append(opts, nucleilib.WithTemplateFilters(*filters))
	}
	// WithInteractshOptions is accepted by the thread-safe engine at creation
	// time only (a second call after initialization is rejected), so it is set
	// exactly once per engine.
	opts = append(opts, noInteractshOpt())
	return opts
}

// noInteractshOpt disables callback-based templates. XLens does not operate
// OOB infrastructure; such templates fail fast instead of hanging.
func noInteractshOpt() nucleilib.NucleiSDKOptions {
	return nucleilib.WithInteractshOptions(nucleilib.InteractshOpts{
		NoInteractsh:   true,
		CacheSize:      5000,
		Eviction:       60 * time.Second,
		CooldownPeriod: 5 * time.Second,
		PollDuration:   5 * time.Second,
	})
}

// engineFor returns a pooled ThreadSafeNucleiEngine for the template set — the
// fast path (templates load once, concurrent jobs share one engine). Headers
// are engine-scoped, so the pool key includes them (one engine per distinct
// auth config). Proxied / restricted scans use singleEngine instead (ADR 0008).
func (a *Adapter) engineFor(dirs []string, headers []string) (*nucleilib.ThreadSafeNucleiEngine, error) {
	key := dirsKey(dirs) + "|auth:" + strings.Join(headers, "\x01")
	a.mu.Lock()
	if e, ok := a.engs[key]; ok {
		a.mu.Unlock()
		return e, nil
	}
	a.mu.Unlock()

	// The engine is process-scoped, not job-scoped: bound to Background so a
	// finished job does not tear it down. Per-job context is passed to
	// ExecuteNucleiWithOptsCtx below. WithHeaders is engine-scoped and
	// thread-safe-compatible, unlike WithProxy/WithSandboxOptions.
	opts := a.sharedOpts(dirs, nil)
	if len(headers) > 0 {
		opts = append(opts, nucleilib.WithHeaders(headers))
	}
	e, err := nucleilib.NewThreadSafeNucleiEngineCtx(context.Background(), opts...) //nolint:contextcheck
	if err != nil {
		return nil, fmt.Errorf("create nuclei engine: %w", err)
	}
	if err := e.GlobalLoadAllTemplates(); err != nil {
		e.Close()
		return nil, fmt.Errorf("load templates: %w", err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if existing, ok := a.engs[key]; ok {
		// Another goroutine won the race; drop ours.
		e.Close()
		return existing, nil
	}
	a.engs[key] = e
	return e, nil
}

// singleEngine builds a job-scoped single-instance engine: the only mode that
// honors WithProxy and WithSandboxOptions. Proxied / local-network-restricted
// scans therefore trade pooling for correctness — the caller owns Close().
func (a *Adapter) singleEngine(ctx context.Context, dirs []string, proxyURL string, filters *nucleilib.TemplateFilters, headers []string) (*nucleilib.NucleiEngine, error) {
	opts := append(a.sharedOpts(dirs, filters),
		nucleilib.WithSandboxOptions(false, a.cfg.RestrictLocalNetwork))
	if proxyURL != "" {
		// Outbound proxy (ADR 0008): nuclei honors http(s) and socks5 URLs;
		// internal requests (e.g. interactsh polling) are routed through it too.
		opts = append(opts, nucleilib.WithProxy([]string{proxyURL}, true))
	}
	if len(headers) > 0 {
		opts = append(opts, nucleilib.WithHeaders(headers))
	}
	e, err := nucleilib.NewNucleiEngineCtx(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("create nuclei engine: %w", err)
	}
	if err := e.LoadAllTemplates(); err != nil {
		e.Close()
		return nil, fmt.Errorf("load templates: %w", err)
	}
	return e, nil
}

func (a *Adapter) Scan(ctx context.Context, q capability.VulnScanQuery, emit func(capability.VulnResult) error) error {
	dirs := q.TemplateDirs
	if len(dirs) == 0 {
		dirs = a.cfg.TemplateDirs
	}
	// Merge the managed root with configured roots, but not with an explicit
	// per-job directory set (single-template DryRun and custom policies).
	mergeManaged := len(dirs) == 0 || sameStringSlice(dirs, a.cfg.TemplateDirs)
	if mergeManaged && a.cfg.DefaultTemplateRoot != "" && rootHasYAML(a.cfg.DefaultTemplateRoot) {
		found := false
		for _, dir := range dirs {
			if filepath.Clean(dir) == filepath.Clean(a.cfg.DefaultTemplateRoot) {
				found = true
				break
			}
		}
		if !found {
			dirs = append(dirs, a.cfg.DefaultTemplateRoot)
		}
	}
	if len(dirs) == 0 {
		return fmt.Errorf("no nuclei templates configured (adapters.nuclei.template_dirs, or drop them into <data>/nuclei-templates/)")
	}
	severities := q.Severities
	if len(severities) == 0 && a.cfg.Severities != "" {
		severities = strings.Split(a.cfg.Severities, ",")
	}
	tags := q.Tags
	if len(tags) == 0 {
		tags = a.cfg.Tags
	}
	filters := nucleilib.TemplateFilters{}
	if len(severities) > 0 {
		filters.Severity = strings.Join(severities, ",")
	}
	if len(tags) > 0 {
		filters.Tags = tags
	}

	var emitMu sync.Mutex
	var emitErr error
	cb := func(event *output.ResultEvent) {
		if event == nil || event.TemplateID == "" {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if emitErr != nil {
			return
		}
		if err := emit(toVulnResult(event)); err != nil {
			emitErr = err
		}
	}

	// Engine mode: the thread-safe engine is the fast pooled path but rejects
	// proxy/sandbox options, so proxied or local-network-restricted scans use a
	// job-scoped single-instance engine that honors them (ADR 0008).
	//
	// Out-of-scope enforcement is layered (ADR 0011): entry targets are
	// guard-filtered by the executor, every HTTP hop goes through the guard
	// proxy, and the sandbox's restrict_local_network (config default true,
	// audit P1-7) denies raw-TCP dials into private/loopback/link-local
	// space. Known residual, accepted in ADR 0011: raw-TCP templates with
	// hardcoded PUBLIC hosts can still dial out of the project scope — nuclei
	// exposes no dialer-level scope hook; the backstops are template trust
	// (curated template dirs) and merger-side out_of_scope tagging of
	// results. restrict_local_network=false is an explicit operator opt-out
	// that also drops the raw-TCP local-network backstop.
	if q.Proxy != "" || a.cfg.RestrictLocalNetwork {
		eng, err := a.singleEngine(ctx, dirs, q.Proxy, &filters, capability.HeaderPairs(q.Headers))
		if err != nil {
			return err
		}
		defer eng.Close()
		eng.LoadTargets(q.Targets, false)
		if err := eng.ExecuteCallbackWithCtx(ctx, cb); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("nuclei execute: %w", err)
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		return emitErr
	}

	engine, err := a.engineFor(dirs, capability.HeaderPairs(q.Headers))
	if err != nil {
		return err
	}

	if err := engine.ExecuteNucleiWithOptsCtx(ctx, q.Targets,
		nucleilib.WithTemplateFilters(filters),
		nucleilib.WithResultCallback(cb)); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("nuclei execute: %w", err)
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	return emitErr
}

func dirsKey(dirs []string) string {
	sorted := append([]string(nil), dirs...)
	sort.Strings(sorted)
	return strings.Join(sorted, "\x00")
}

func toVulnResult(e *output.ResultEvent) capability.VulnResult {
	out := capability.VulnResult{
		TemplateID:  e.TemplateID,
		Name:        e.Info.Name,
		Host:        e.Host,
		MatchedAt:   e.Matched,
		IP:          e.IP,
		Type:        e.Type,
		CURLCommand: e.CURLCommand,
		Extracted:   e.ExtractedResults,
		// 漏洞详情字段（P0）
		Description: e.Info.Description,
		TemplateURL: e.TemplateURL,
		MatcherName: e.MatcherName,
		Request:     truncateDump(e.Request, 8192),
		Response:    truncateDump(e.Response, 8192),
	}
	// MatchedAt 为空时用 URL 兜底
	if out.MatchedAt == "" && e.URL != "" {
		out.MatchedAt = e.URL
	}
	out.Severity = strings.ToLower(e.Info.SeverityHolder.Severity.String())
	for _, t := range strings.Split(e.Info.Tags.String(), ",") {
		if t = strings.TrimSpace(t); t != "" {
			out.Tags = append(out.Tags, t)
		}
	}
	// 参考链接
	if e.Info.Reference != nil {
		for _, r := range e.Info.Reference.ToSlice() {
			if r != "" {
				out.Reference = append(out.Reference, r)
			}
		}
	}
	// 分类信息（CVSS/CVE/CWE）
	if e.Info.Classification != nil {
		if cves := e.Info.Classification.CVEID.ToSlice(); len(cves) > 0 {
			out.CVEID = strings.Join(cves, ", ")
		}
		if cwes := e.Info.Classification.CWEID.ToSlice(); len(cwes) > 0 {
			out.CWEID = strings.Join(cwes, ", ")
		}
		if e.Info.Classification.CVSSScore > 0 {
			out.CVSSScore = strconv.FormatFloat(float64(e.Info.Classification.CVSSScore), 'f', 1, 32)
		}
	}
	return out
}

// truncateDump caps request/response dumps to avoid bloating SQLite attrs.
// nuclei dumps can be large; 8KB is enough to see the evidence without
// unbounded storage growth.
func truncateDump(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n... (truncated, " + strconv.Itoa(len(s)) + " bytes total)"
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if filepath.Clean(a[i]) != filepath.Clean(b[i]) {
			return false
		}
	}
	return true
}

// rootHasYAML reports whether the root contains at least one template file.
func rootHasYAML(root string) bool {
	found := false
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipAll
		}
		if !d.IsDir() {
			ext := filepath.Ext(path)
			if ext == ".yaml" || ext == ".yml" {
				found = true
				return filepath.SkipAll
			}
		}
		return nil
	})
	return found
}
