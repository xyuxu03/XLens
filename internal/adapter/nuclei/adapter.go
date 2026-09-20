package nuclei

import (
	"context"
	"fmt"
	"log/slog"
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

type Adapter struct {
	cfg Config
	log *slog.Logger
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
	return &Adapter{cfg: cfg, log: log}
}

func (a *Adapter) Scan(ctx context.Context, q capability.VulnScanQuery, emit func(capability.VulnResult) error) error {
	dirs := q.TemplateDirs
	if len(dirs) == 0 {
		dirs = a.cfg.TemplateDirs
	}
	if len(dirs) == 0 {
		return fmt.Errorf("no template directories configured (adapters.nuclei.template_dirs / tools/tmpl-sync)")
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

	opts := []nucleilib.NucleiSDKOptions{
		nucleilib.WithTemplatesOrWorkflows(nucleilib.TemplateSources{Templates: dirs}),
		nucleilib.WithTemplateFilters(filters),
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

	var emitMu sync.Mutex
	var emitErr error
	opts = append(opts, nucleilib.WithResultCallback(func(event *output.ResultEvent) {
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
	}))

	engine, err := nucleilib.NewNucleiEngineCtx(ctx, opts...)
	if err != nil {
		return fmt.Errorf("create nuclei engine: %w", err)
	}
	defer engine.Close()

	if err := engine.LoadAllTemplates(); err != nil {
		return fmt.Errorf("load templates: %w", err)
	}

	engine.LoadTargets(q.Targets, false)
	if err := engine.ExecuteCallbackWithCtx(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("nuclei execute: %w", err)
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	return emitErr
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
