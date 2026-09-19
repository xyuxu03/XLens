package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/adapter/alterx"
	"github.com/xyuxu/xlens/internal/adapter/dnsx"
	"github.com/xyuxu/xlens/internal/adapter/httpx"
	"github.com/xyuxu/xlens/internal/adapter/subfinder"
	"github.com/xyuxu/xlens/internal/adapter/tlsx"
	"github.com/xyuxu/xlens/internal/config"
	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/event"
	"github.com/xyuxu/xlens/internal/core/pipeline"
	"github.com/xyuxu/xlens/internal/core/task"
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
	case "version":
		fmt.Println("xlens", version)
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: xlens <serve|migrate|discover|version> [flags]")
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
	execs := []task.Executor{
		subfinder.NewExecutor(subfinderAdapter),
		dnsx.NewExecutor(dnsxAdapter),
		httpx.NewExecutor(httpxAdapter),
		tlsx.NewExecutor(tlsxAdapter),
		alterx.NewExecutor(alterxAdapter, dnsxAdapter),
	}
	return execs, func() {}, nil
}

func newEngineWithPipeline(c *config.Config, taskStore task.Store, graphStore asset.Store,
	projects asset.ProjectStore, bus *event.Bus, log *slog.Logger,
) (*task.Engine, *pipeline.LazySubmitter, error) {
	submitter := &pipeline.LazySubmitter{}
	graph := pipeline.NewGraph(
		asset.NewGraph(graphStore, log), graphStore, projects, submitter,
		pipeline.Config{Rules: pipeline.PassiveRules()},
		log,
	)
	engine := task.New(engineConfigFrom(c), taskStore, graph, bus, log)
	submitter.Set(engine)
	return engine, submitter, nil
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
	autoMigrate := fs.Bool("migrate", true, "run migrations before starting")
	c := loadConfig(fs)
	log := setupLog(c)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *autoMigrate {
		if err := storage.Migrate(ctx, c.Database.DSN); err != nil {
			log.Error("migration failed", "err", err)
			os.Exit(1)
		}
	}
	pool, err := storage.Connect(ctx, c.Database.DSN)
	if err != nil {
		log.Error("database connect failed", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	taskStore := storage.NewTaskRepo(pool)
	assetRepo := storage.NewAssetRepo(pool)
	projectRepo := storage.NewProjectRepo(pool)
	bus := event.NewBus()

	engine, _, err := newEngineWithPipeline(c, taskStore, assetRepo, projectRepo, bus, log)
	if err != nil {
		log.Error("engine init failed", "err", err)
		os.Exit(1)
	}
	execs, closer, err := buildExecutors(c, log)
	if err != nil {
		log.Error("build executors failed", "err", err)
		os.Exit(1)
	}
	defer closer()
	for _, ex := range execs {
		if err := engine.Register(ex); err != nil {
			log.Error("register executor failed", "err", err)
			os.Exit(1)
		}
	}
	if err := engine.Start(ctx); err != nil {
		log.Error("engine start failed", "err", err)
		os.Exit(1)
	}

	log.Info("xlens core started", "version", version, "listen", c.Listen, "capabilities", len(execs))

	<-ctx.Done()
	log.Info("shutting down")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	if err := engine.Shutdown(shutCtx); err != nil {
		log.Error("engine shutdown error", "err", err)
	}
	pool.Close()
	log.Info("stopped")
}

func runDiscover(args []string) {
	fs := flag.NewFlagSet("discover", flag.ExitOnError)
	domain := fs.String("domain", "", "root domain to discover")
	useMem := fs.Bool("mem", false, "use in-memory storage instead of postgres")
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

	var taskStore task.Store
	var graphStore asset.Store
	var projectStore asset.ProjectStore
	if *useMem {
		m := mem.New()
		taskStore = m
		graphStore = m
		projectStore = m
	} else {
		if err := storage.Migrate(ctx, c.Database.DSN); err != nil {
			log.Error("migration failed", "err", err)
			os.Exit(1)
		}
		pool, err := storage.Connect(ctx, c.Database.DSN)
		if err != nil {
			log.Error("database connect failed", "err", err)
			os.Exit(1)
		}
		defer pool.Close()
		taskStore = storage.NewTaskRepo(pool)
		graphStore = storage.NewAssetRepo(pool)
		projectStore = storage.NewProjectRepo(pool)
	}

	pid := uuid.NewString()
	if err := projectStore.CreateProject(ctx, &asset.Project{
		ID: pid, Name: "discover-" + root, ScopeDomains: []string{root},
		CreatedAt: time.Now(),
	}); err != nil {
		log.Error("create project failed", "err", err)
		os.Exit(1)
	}

	engine, _, err := newEngineWithPipeline(c, taskStore, graphStore, projectStore, event.NewBus(), log)
	if err != nil {
		log.Error("engine init failed", "err", err)
		os.Exit(1)
	}
	execs, closer, err := buildExecutors(c, log)
	if err != nil {
		log.Error("build executors failed", "err", err)
		os.Exit(1)
	}
	defer closer()
	for _, ex := range execs {
		if err := engine.Register(ex); err != nil {
			log.Error("register executor failed", "err", err)
			os.Exit(1)
		}
	}
	if err := engine.Start(ctx); err != nil {
		log.Error("engine start failed", "err", err)
		os.Exit(1)
	}

	jobs := []*task.Job{
		{Capability: "subfinder", Params: map[string]any{"domain": root}},
		{Capability: "dnsx", Params: map[string]any{"names": []string{root}, "cdn_check": true}},
	}
	if *withAlterx {
		jobs = append(jobs, &task.Job{Capability: "alterx", Params: map[string]any{
			"domains": []string{root}, "root": root, "limit": 300, "drop_wildcard": true,
		}})
	}
	tsk := &task.Task{ProjectID: pid, Kind: "discover", Params: map[string]any{"domain": root}}
	if err := engine.SubmitTask(ctx, tsk, jobs); err != nil {
		log.Error("submit task failed", "err", err)
		os.Exit(1)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := engine.Wait(waitCtx, tsk.ID); err != nil {
		log.Error("task wait failed", "err", err)
	}
	if err := engine.Shutdown(waitCtx); err != nil {
		log.Error("engine shutdown error", "err", err)
	}

	got, err := taskStore.GetTask(context.Background(), tsk.ID)
	if err == nil {
		log.Info("task finished",
			"status", got.Status, "partial_ok", got.PartialOK,
			"jobs", fmt.Sprintf("%d/%d", got.Progress.DoneJobs, got.Progress.TotalJobs),
			"findings", got.Progress.Findings)
	}
	printAssets(ctx, log, graphStore, pid)
}

func printAssets(ctx context.Context, log *slog.Logger, store asset.Store, pid string) {
	q, ok := store.(asset.QueryStore)
	if !ok {
		return
	}
	for _, typ := range []asset.Type{
		asset.TypeDomain, asset.TypeSubdomain, asset.TypeIP, asset.TypeURL, asset.TypeTechnology,
		asset.TypeCertificate, asset.TypeASN, asset.TypeCDN, asset.TypeWAF, asset.TypeVulnerability,
	} {
		assets, err := q.ListAssets(ctx, asset.AssetQuery{ProjectID: pid, Types: []asset.Type{typ}, Limit: 100})
		if err != nil {
			log.Error("list assets failed", "type", typ, "err", err)
			continue
		}
		if len(assets) == 0 {
			continue
		}
		log.Info("assets", "type", typ, "count", len(assets))
		for i, a := range assets {
			if i >= 10 {
				log.Info("assets", "type", typ, "more", len(assets)-10)
				break
			}
			log.Info("  asset", "value", a.Value, "source", a.Source)
		}
	}
}
