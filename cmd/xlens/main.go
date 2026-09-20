package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/adapter/alterx"
	"github.com/xyuxu/xlens/internal/adapter/asn"
	"github.com/xyuxu/xlens/internal/adapter/dnsx"
	"github.com/xyuxu/xlens/internal/adapter/httpx"
	"github.com/xyuxu/xlens/internal/adapter/interactsh"
	"github.com/xyuxu/xlens/internal/adapter/katana"
	"github.com/xyuxu/xlens/internal/adapter/naabu"
	"github.com/xyuxu/xlens/internal/adapter/nuclei"
	"github.com/xyuxu/xlens/internal/adapter/subfinder"
	"github.com/xyuxu/xlens/internal/adapter/tlsx"
	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/config"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/pipeline"
	"github.com/xyuxu/xlens/internal/core/task"
	xlensmcp "github.com/xyuxu/xlens/internal/mcp"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/storage/mem"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		runServe(os.Args[2:])
	case "migrate":
		runMigrate(os.Args[2:])
	case "discover":
		runDiscover(os.Args[2:])
	case "mcp":
		runMCPStdio(os.Args[2:])
	case "version":
		fmt.Println("xlens", version)
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: xlens <serve|migrate|discover|mcp|version> [flags]")
}

func loadConfig(fs *flag.FlagSet) *config.Config {
	cfgPath := fs.String("config", "xlens.yaml", "path to config file")
	_ = fs.Parse(os.Args[2:])
	c, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(1)
	}
	return c
}

func setupLog(c *config.Config) *slog.Logger {
	var handler slog.Handler
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	switch c.Log.Level {
	case "debug":
		opts.Level = slog.LevelDebug
	case "warn":
		opts.Level = slog.LevelWarn
	}
	if c.Log.Format == "json" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	logger := slog.New(handler)
	slog.SetDefault(logger)
	return logger
}

type stack struct {
	engine  *task.Engine
	service *service.Service
	cleanup func()
}

func buildStack(ctx context.Context, c *config.Config, log *slog.Logger, memMode bool) (*stack, error) {
	var projects asset.ProjectStore
	var assets asset.Store
	var taskStore task.Store
	var cleanup = func() {}
	if memMode {
		m := mem.New()
		projects = m
		assets = m
		taskStore = m
	} else {
		if err := storage.Migrate(ctx, c.Database.DSN); err != nil {
			return nil, fmt.Errorf("migration: %w", err)
		}
		pool, err := storage.Connect(ctx, c.Database.DSN)
		if err != nil {
			return nil, fmt.Errorf("database connect: %w", err)
		}
		projects = storage.NewProjectRepo(pool)
		assets = storage.NewAssetRepo(pool)
		taskStore = storage.NewTaskRepo(pool)
		cleanup = pool.Close
	}
	bus := event.NewBus()
	submitter := &pipeline.LazySubmitter{}
	graph := pipeline.NewGraph(
		asset.NewGraph(assets, log), assets, projects, submitter,
		pipeline.Config{Rules: pipeline.PassiveRules()},
		log,
	)
	engine := task.New(engineConfigFrom(c), taskStore, graph, bus, log)
	submitter.Set(engine)
	execs, closer, err := buildExecutors(c, log)
	if err != nil {
		cleanup()
		return nil, err
	}
	for _, ex := range execs {
		if err := engine.Register(ex); err != nil {
			cleanup()
			return nil, err
		}
	}
	if err := engine.Start(ctx); err != nil {
		cleanup()
		return nil, err
	}
	svc, err := service.New(projects, assets, taskStore, engine, bus, log)
	if err != nil {
		cleanup()
		return nil, err
	}
	if c.OOB.Enabled && c.OOB.ServerURL != "" {
		oobAdapter := interactsh.New(interactsh.Config{
			ServerURL:    c.OOB.ServerURL,
			Token:        c.OOB.Token,
			PollInterval: c.OOB.PollInterval,
		}, log)
		svc.SetOOB(oobAdapter, c.OOB.SessionTTL)
		log.Info("oob component enabled", "server", c.OOB.ServerURL)
	} else {
		log.Info("oob component disabled (oob.enabled=false 或 oob.server_url 未配置)")
	}
	_ = closer
	return &stack{engine: engine, service: svc, cleanup: cleanup}, nil
}

func (s *stack) shutdown(timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	err := s.engine.Shutdown(ctx)
	s.cleanup()
	return err
}

func buildExecutors(c *config.Config, log *slog.Logger) ([]task.Executor, func(), error) {
	dnsxAdapter, err := dnsx.New(dnsx.Config{
		Resolvers:   c.Adapters.DNSX.Resolvers,
		Concurrency: c.Adapters.DNSX.Concurrency,
	}, log)
	if err != nil {
		return nil, nil, err
	}
	httpxAdapter := httpx.New(httpx.Config{}, log)
	tlsxAdapter, err := tlsx.New(tlsx.Config{}, log)
	if err != nil {
		return nil, nil, err
	}
	subfinderAdapter := subfinder.New(subfinder.Config{
		ProviderConfig: c.Adapters.Subfinder.ProviderConfig,
		Sources:        c.Adapters.Subfinder.Sources,
		ExcludeSources: c.Adapters.Subfinder.ExcludeSources,
	}, log)
	alterxAdapter := alterx.New(log)
	asnAdapter, err := asn.New(asn.Config{}, log)
	if err != nil {
		return nil, nil, err
	}
	naabuAdapter := naabu.New(naabu.Config{
		ScanType: c.Adapters.Naabu.ScanMode,
		Rate:     c.Adapters.Naabu.Rate,
		Retries:  c.Adapters.Naabu.Retries,
		Timeout:  c.Adapters.Naabu.Timeout,
	}, log)
	katanaAdapter := katana.New(katana.Config{
		DefaultDepth: c.Adapters.Katana.Depth,
		RateLimit:    c.Adapters.Katana.RateLimit,
		Concurrency:  c.Adapters.Katana.Concurrency,
		Timeout:      c.Adapters.Katana.Timeout,
	}, log)
	nucleiAdapter := nuclei.New(nuclei.Config{
		TemplateDirs:         c.Adapters.Nuclei.TemplateDirs,
		Severities:           c.Adapters.Nuclei.Severities,
		Tags:                 c.Adapters.Nuclei.Tags,
		TemplateThreads:      c.Adapters.Nuclei.TemplateThreads,
		HostThreads:          c.Adapters.Nuclei.HostThreads,
		Timeout:              c.Adapters.Nuclei.Timeout,
		RestrictLocalNetwork: c.Adapters.Nuclei.RestrictLocalNetwork,
		OOBEnabled:           c.OOB.Enabled && c.OOB.ServerURL != "",
		OOBServerURL:         c.OOB.ServerURL,
		OOBToken:             c.OOB.Token,
	}, log)
	execs := []task.Executor{
		subfinder.NewExecutor(subfinderAdapter),
		dnsx.NewExecutor(dnsxAdapter),
		httpx.NewExecutor(httpxAdapter),
		tlsx.NewExecutor(tlsxAdapter),
		alterx.NewExecutor(alterxAdapter, dnsxAdapter),
		naabu.NewExecutor(naabuAdapter),
		asn.NewExecutor(asnAdapter),
		katana.NewExecutor(katanaAdapter),
		nuclei.NewExecutor(nucleiAdapter),
	}
	return execs, func() {}, nil
}

func engineConfigFrom(c *config.Config) task.Config {
	tc := task.Config{
		DefaultConcurrency: c.Engine.DefaultConcurrency,
		DefaultTimeout:     c.Engine.DefaultTimeout,
		DefaultMaxAttempts: c.Engine.DefaultMaxAttempts,
		QueueSize:          c.Engine.QueueSize,
		Capabilities:       map[string]task.CapabilityConfig{},
	}
	for name, cc := range c.Engine.Capabilities {
		tc.Capabilities[name] = task.CapabilityConfig{
			Concurrency: cc.Concurrency,
			Timeout:     cc.Timeout,
			MaxAttempts: cc.MaxAttempts,
		}
	}
	return tc
}

func runMigrate(args []string) {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	c := loadConfig(fs)
	log := setupLog(c)
	ctx := context.Background()
	if err := storage.Migrate(ctx, c.Database.DSN); err != nil {
		log.Error("migration failed", "err", err)
		os.Exit(1)
	}
	log.Info("migrations applied")
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	memMode := fs.Bool("mem", false, "use in-memory storage (demo mode, no postgres)")
	c := loadConfig(fs)
	log := setupLog(c)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := buildStack(ctx, c, log, *memMode)
	if err != nil {
		log.Error("stack init failed", "err", err)
		os.Exit(1)
	}

	router := api.NewRouter(st.service, api.Options{Token: c.Token})

	mcpServer, err := xlensmcp.NewMCPServer(xlensmcp.ServerDeps{Service: st.service, Version: version})
	if err != nil {
		log.Error("mcp server init failed", "err", err)
		os.Exit(1)
	}
	mcpHandler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return mcpServer }, nil)
	router.Any("/mcp", gin.WrapH(mcpHandler))

	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           router,
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		log.Info("xlens listening", "addr", c.Listen, "version", version,
			"capabilities", strings.Join(st.service.Capabilities(), ","), "mem_mode", *memMode)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server error", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	log.Info("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
	if err := st.shutdown(10 * time.Second); err != nil {
		log.Error("engine shutdown error", "err", err)
	}
	log.Info("stopped")
}

func runMCPStdio(args []string) {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	memMode := fs.Bool("mem", false, "use in-memory storage (demo mode)")
	c := loadConfig(fs)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := buildStack(ctx, c, log, *memMode)
	if err != nil {
		fmt.Fprintln(os.Stderr, "stack init failed:", err)
		os.Exit(1)
	}
	defer func() { _ = st.shutdown(5 * time.Second) }()

	mcpServer, err := xlensmcp.NewMCPServer(xlensmcp.ServerDeps{Service: st.service, Version: version})
	if err != nil {
		fmt.Fprintln(os.Stderr, "mcp init failed:", err)
		os.Exit(1)
	}
	if err := mcpServer.Run(ctx, &mcpsdk.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "mcp run error:", err)
		os.Exit(1)
	}
}

func runDiscover(args []string) {
	fs := flag.NewFlagSet("discover", flag.ExitOnError)
	domain := fs.String("domain", "", "root domain to discover")
	memMode := fs.Bool("mem", false, "use in-memory storage")
	withAlterx := fs.Bool("alterx", false, "also run alterx permutation round")
	c := loadConfig(fs)
	log := setupLog(c)
	if *domain == "" {
		fmt.Fprintln(os.Stderr, "discover: --domain is required")
		os.Exit(2)
	}
	root, err := asset.Normalize(asset.TypeDomain, *domain)
	if err != nil {
		fmt.Fprintln(os.Stderr, "discover: invalid domain:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := buildStack(ctx, c, log, *memMode)
	if err != nil {
		log.Error("stack init failed", "err", err)
		os.Exit(1)
	}

	project, err := st.service.CreateProject(ctx, "discover-"+root, []string{root}, nil)
	if err != nil {
		log.Error("create project failed", "err", err)
		os.Exit(1)
	}

	req := service.CreateTaskRequest{
		ProjectID: project.ID,
		Recipe:    "passive_recon",
		Params:    map[string]any{"domain": root},
	}
	t, err := st.service.CreateTask(ctx, req)
	if err != nil {
		log.Error("create task failed", "err", err)
		os.Exit(1)
	}
	if *withAlterx {
		subdomains, _ := st.service.QueryAssets(ctx, asset.AssetQuery{
			ProjectID: project.ID, Types: []asset.Type{asset.TypeSubdomain}, Limit: 50,
		})
		samples := make([]string, 0, len(subdomains))
		for _, s := range subdomains {
			if s.Value != root {
				samples = append(samples, s.Value)
			}
		}
		if len(samples) > 0 {
			if _, err := st.service.CreateTask(ctx, service.CreateTaskRequest{
				ProjectID:  project.ID,
				Capability: "alterx",
				Params:     map[string]any{"domains": samples, "root": root, "limit": 300, "drop_wildcard": true},
			}); err != nil {
				log.Warn("alterx round failed", "err", err)
			}
		}
	}

	waitCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	_ = st.engine.Wait(waitCtx, t.ID)
	if t2, err := st.service.GetTask(context.Background(), t.ID); err == nil {
		log.Info("task finished",
			"status", t2.Status, "partial_ok", t2.PartialOK,
			"jobs", fmt.Sprintf("%d/%d", t2.Progress.DoneJobs, t2.Progress.TotalJobs),
			"findings", t2.Progress.Findings)
	}
	assets, err := st.service.QueryAssets(context.Background(), asset.AssetQuery{ProjectID: project.ID, Limit: 1000})
	if err != nil {
		log.Error("query assets failed", "err", err)
	}
	byType := map[asset.Type]int{}
	for _, a := range assets {
		byType[a.Type]++
	}
	for _, typ := range []asset.Type{
		asset.TypeDomain, asset.TypeSubdomain, asset.TypeIP, asset.TypeURL, asset.TypeService,
		asset.TypeTechnology, asset.TypeCertificate, asset.TypeCDN, asset.TypeWAF,
		asset.TypePort, asset.TypeASN, asset.TypeVulnerability,
	} {
		if byType[typ] > 0 {
			log.Info("assets", "type", typ, "count", byType[typ])
		}
	}
	for _, a := range assets {
		if a.Type == asset.TypeSubdomain || a.Type == asset.TypeURL || a.Type == asset.TypeCertificate {
			log.Info("  asset", "type", a.Type, "value", a.Value, "source", a.Source)
		}
	}
	_ = st.shutdown(10 * time.Second)
}
