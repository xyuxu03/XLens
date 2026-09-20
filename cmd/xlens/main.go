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

	"github.com/xyuxu/xlens/internal/adapter/alterx"
	"github.com/xyuxu/xlens/internal/adapter/asn"
	"github.com/xyuxu/xlens/internal/adapter/dnsx"
	"github.com/xyuxu/xlens/internal/adapter/httpx"
	"github.com/xyuxu/xlens/internal/adapter/katana"
	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/adapter/naabu"
	"github.com/xyuxu/xlens/internal/adapter/nuclei"
	"github.com/xyuxu/xlens/internal/adapter/subfinder"
	"github.com/xyuxu/xlens/internal/adapter/tlsx"
	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/config"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/rate"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/storage"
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
	case "version":
		fmt.Println("xlens", version)
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: xlens <serve|migrate|version> [flags]")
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

// runServe assembles the full Scanner Platform runtime (M4): PG store,
// planner, persistent queue, hierarchical rate controller, PD adapters behind
// typed executors, scheduler + worker pool, and the REST/SSE API. Control
// plane and worker plane run in one process (MVP, architecture §2).
func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	c := loadConfig(fs)
	log := setupLog(c)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Storage.
	db, err := storage.Connect(ctx, c.Database.DSN)
	if err != nil {
		log.Error("connect database", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := storage.Migrate(ctx, c.Database.DSN); err != nil {
		log.Error("migration failed", "err", err)
		os.Exit(1)
	}
	store := storage.NewStore(db)

	// Platform rate ceilings (global → scan → group → host, cross-scan shared).
	rateCtl := rate.New(rateConfig(c))
	defer rateCtl.Close()
	go sweepRateBuckets(ctx, rateCtl, log)

	// Scanner core.
	cidr := mapcidr.New()
	pl := planner.New(cidr)
	q := queue.New(store,
		queue.WithLeaseTTL(60*time.Second),
		queue.WithMaxAttempts(c.Engine.DefaultMaxAttempts),
	)
	findings := count.NewStageFindings()
	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{}, log).
		WithCancels(reg).
		WithFindings(findings)

	execs, closers, err := buildExecutors(c, store, rateCtl, log)
	if err != nil {
		log.Error("build executors", "err", err)
		os.Exit(1)
	}
	defer closeAll(closers, log)

	emit := service.NewEmitFactory(store, store, findings, log)
	wpool := worker.New(q, execs, emit, worker.Config{
		Owner:    "xlens",
		Slots:    workerSlots(c, execs),
		LeaseTTL: 60 * time.Second,
	}, log).WithCancels(reg)

	go func() {
		if err := sch.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Error("scheduler stopped", "err", err)
		}
	}()
	workersDone := make(chan struct{})
	go func() {
		defer close(workersDone)
		_ = wpool.Run(ctx)
	}()

	// API (REST + SSE on top of the service layer).
	svc := service.New(store, store, store, pl, sch, log)
	router := gin.New()
	router.Use(gin.Recovery())
	api.New(svc, c.Token).Mount(router)
	health := func(gc *gin.Context) {
		gc.JSON(http.StatusOK, gin.H{"status": "ok", "version": version})
	}
	router.GET("/health", health)
	router.GET("/api/v1/health", health)

	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           router,
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		log.Info("xlens listening", "addr", c.Listen, "version", version,
			"capabilities", len(execs), "workers", wpool.Capabilities())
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
	select {
	case <-workersDone:
	case <-time.After(15 * time.Second):
		log.Warn("workers did not drain in time")
	}
	log.Info("stopped")
}

// buildExecutors wires the PD adapters behind typed executors with base
// queries derived from the platform config. PD parameters never cross this
// boundary (architecture §12).
func buildExecutors(c *config.Config, outputs exec.OutputStore, rateCtl *rate.Controller, log *slog.Logger) (map[string]model.Executor, []func(), error) {
	var closers []func()

	subAd := subfinder.New(subfinder.Config{
		ProviderConfig: c.Adapters.Subfinder.ProviderConfig,
		Sources:        c.Adapters.Subfinder.Sources,
		ExcludeSources: c.Adapters.Subfinder.ExcludeSources,
	}, log)
	dnsAd, err := dnsx.New(dnsx.Config{
		Resolvers:   c.Adapters.DNSX.Resolvers,
		Concurrency: c.Adapters.DNSX.Concurrency,
	}, log)
	if err != nil {
		return nil, nil, err
	}
	httpAd := httpx.New(httpx.Config{}, log)
	tlsAd, err := tlsx.New(tlsx.Config{}, log)
	if err != nil {
		return nil, nil, err
	}
	portAd := naabu.New(naabu.Config{
		ScanType: c.Adapters.Naabu.ScanMode,
		Rate:     c.Adapters.Naabu.Rate,
		Retries:  c.Adapters.Naabu.Retries,
		Timeout:  c.Adapters.Naabu.Timeout,
	}, log)
	crawlAd := katana.New(katana.Config{
		DefaultDepth: c.Adapters.Katana.Depth,
		Concurrency:  c.Adapters.Katana.Concurrency,
		RateLimit:    c.Adapters.Katana.RateLimit,
		Timeout:      c.Adapters.Katana.Timeout,
	}, log)
	vulnAd := nuclei.New(nuclei.Config{
		TemplateDirs:         c.Adapters.Nuclei.TemplateDirs,
		Severities:           c.Adapters.Nuclei.Severities,
		Tags:                 c.Adapters.Nuclei.Tags,
		TemplateThreads:      c.Adapters.Nuclei.TemplateThreads,
		HostThreads:          c.Adapters.Nuclei.HostThreads,
		Timeout:              c.Adapters.Nuclei.Timeout,
		OOBEnabled:           c.OOB.Enabled,
		OOBServerURL:         c.OOB.ServerURL,
		OOBToken:             c.OOB.Token,
		RestrictLocalNetwork: c.Adapters.Nuclei.RestrictLocalNetwork,
	}, log)
	closers = append(closers, vulnAd.Close)
	asnAd, err := asn.New(asn.Config{}, log)
	if err != nil {
		return nil, nil, err
	}
	genAd := alterx.New(log)

	// Base queries translate platform config into capability semantics; the
	// per-stage policy snapshot governs scheduling (concurrency/batch) on the
	// worker side.
	defaultExec := policy.ExecutionPolicy{Timeout: c.Engine.DefaultTimeout}
	execs := map[string]model.Executor{
		"subdomain": exec.Subdomain(subAd, exec.SubdomainQuery(defaultExec, policy.SubdomainOptions{
			Sources: c.Adapters.Subfinder.Sources,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"resolve": exec.Resolve(dnsAd, exec.ResolveQuery(policy.ExecutionPolicy{
			Concurrency: c.Adapters.DNSX.Concurrency,
			Timeout:     c.Engine.DefaultTimeout,
		}, policy.DNSOptions{
			Resolvers: c.Adapters.DNSX.Resolvers,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"generate": exec.Generate(genAd, exec.GeneratorQuery(defaultExec, policy.BruteforceOptions{})).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"port_scan": exec.Port(portAd, exec.PortQuery(policy.ExecutionPolicy{
			PPS:     c.Adapters.Naabu.Rate,
			Timeout: c.Adapters.Naabu.Timeout,
		}, policy.PortOptions{Mode: c.Adapters.Naabu.ScanMode})).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassPPS),
		"http_probe": exec.HTTP(httpAd, exec.HTTPQuery(policy.ExecutionPolicy{
			Concurrency: c.Engine.For("http_probe").Concurrency,
			Timeout:     c.Engine.DefaultTimeout,
		}, policy.HTTPOptions{})).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"tls_inspect": exec.TLS(tlsAd, exec.TLSQuery(policy.ExecutionPolicy{
			Concurrency: c.Engine.For("tls_inspect").Concurrency,
			Timeout:     c.Engine.DefaultTimeout,
		}, policy.TLSOptions{})).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"crawl": exec.Crawl(crawlAd, exec.CrawlQuery(policy.ExecutionPolicy{
			Timeout: c.Adapters.Katana.Timeout,
		}, policy.CrawlOptions{
			Depth:     c.Adapters.Katana.Depth,
			RateLimit: c.Adapters.Katana.RateLimit,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"vuln_scan": exec.VulnScan(vulnAd, exec.VulnScanQuery(policy.ExecutionPolicy{
			Timeout: c.Adapters.Nuclei.Timeout,
		}, policy.VulnOptions{
			Tags:         c.Adapters.Nuclei.Tags,
			Severities:   strings.Split(c.Adapters.Nuclei.Severities, ","),
			TemplateDirs: c.Adapters.Nuclei.TemplateDirs,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"asn_resolve": exec.ASN(asnAd).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
	}
	return execs, closers, nil
}

func workerSlots(c *config.Config, execs map[string]model.Executor) map[string]int {
	slots := make(map[string]int, len(execs))
	for capName := range execs {
		slots[capName] = c.Engine.For(capName).Concurrency
	}
	return slots
}

func rateConfig(c *config.Config) rate.Config {
	build := func(qps float64, pps int) map[rate.Class]rate.Rate {
		m := map[rate.Class]rate.Rate{}
		if qps > 0 {
			m[rate.ClassQPS] = rate.Rate{PerSecond: qps}
		}
		if pps > 0 {
			m[rate.ClassPPS] = rate.Rate{PerSecond: float64(pps)}
		}
		return m
	}
	return rate.Config{
		Global:   build(c.Engine.Rate.GlobalQPS, c.Engine.Rate.GlobalPPS),
		PerGroup: build(c.Engine.Rate.PerGroupQPS, c.Engine.Rate.PerGroupPPS),
		PerHost:  build(c.Engine.Rate.PerHostQPS, c.Engine.Rate.PerHostPPS),
	}
}

func sweepRateBuckets(ctx context.Context, ctl *rate.Controller, log *slog.Logger) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n := ctl.Sweep(rate.DefaultIdleTTL); n > 0 && log != nil {
				log.Debug("rate buckets swept", "count", n)
			}
		}
	}
}

func closeAll(closers []func(), log *slog.Logger) {
	for _, fn := range closers {
		fn()
	}
}
