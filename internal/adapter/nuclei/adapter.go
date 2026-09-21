package nuclei

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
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
	OOBServerURL         string
	OOBToken             string
	OOBEnabled           bool
	RestrictLocalNetwork bool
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

// engineFor returns a pooled ThreadSafeNucleiEngine for the template set and
// proxy pair (both are engine-scoped, ADR 0008: WithProxy must be applied at
// engine creation).
func (a *Adapter) engineFor(dirs []string, proxyURL string) (*nucleilib.ThreadSafeNucleiEngine, error) {
	key := dirsKey(dirs) + "|proxy:" + proxyURL
	a.mu.Lock()
	if e, ok := a.engs[key]; ok {
		a.mu.Unlock()
		return e, nil
	}
	a.mu.Unlock()

	opts := []nucleilib.NucleiSDKOptions{
		nucleilib.WithTemplatesOrWorkflows(nucleilib.TemplateSources{Templates: dirs}),
		nucleilib.DisableUpdateCheck(),
		nucleilib.WithSandboxOptions(false, a.cfg.RestrictLocalNetwork),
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
	// Outbound proxy (ADR 0008): nuclei honors http(s) and socks5 proxy URLs;
	// internal requests (e.g. interactsh polling) are routed through it too.
	if proxyURL != "" {
		opts = append(opts, nucleilib.WithProxy([]string{proxyURL}, true))
	}
	if a.cfg.OOBEnabled && a.cfg.OOBServerURL != "" {
		opts = append(opts, nucleilib.WithInteractshOptions(nucleilib.InteractshOpts{
			ServerURL:      a.cfg.OOBServerURL,
			Authorization:  a.cfg.OOBToken,
			CacheSize:      5000,
			Eviction:       60 * time.Second,
			CooldownPeriod: 5 * time.Second,
			PollDuration:   5 * time.Second,
		}))
	} else {
		opts = append(opts, nucleilib.WithInteractshOptions(nucleilib.InteractshOpts{
			NoInteractsh:   true,
			CacheSize:      5000,
			Eviction:       60 * time.Second,
			CooldownPeriod: 5 * time.Second,
			PollDuration:   5 * time.Second,
		}))
	}

	// The engine is process-scoped, not job-scoped: bound to Background so a
	// finished job does not tear it down. Per-job context is passed to
	// ExecuteNucleiWithOptsCtx below.
	e, err := nucleilib.NewThreadSafeNucleiEngineCtx(context.Background(), opts...)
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

func (a *Adapter) Scan(ctx context.Context, q capability.VulnScanQuery, emit func(capability.VulnResult) error) error {
	dirs := q.TemplateDirs
	if len(dirs) == 0 {
		dirs = a.cfg.TemplateDirs
	}
	if len(dirs) == 0 {
		return fmt.Errorf("no template directories configured (adapters.nuclei.template_dirs / make release)")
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

	engine, err := a.engineFor(dirs, q.Proxy)
	if err != nil {
		return err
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
	}
	out.Severity = strings.ToLower(e.Info.SeverityHolder.Severity.String())
	for _, t := range strings.Split(e.Info.Tags.String(), ",") {
		if t = strings.TrimSpace(t); t != "" {
			out.Tags = append(out.Tags, t)
		}
	}
	return out
}
