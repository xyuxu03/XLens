package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/adapter/apiextract"
	"github.com/xyuxu/xlens/internal/adapter/asn"
	"github.com/xyuxu/xlens/internal/adapter/brutusx"
	"github.com/xyuxu/xlens/internal/adapter/bulkdns"
	"github.com/xyuxu/xlens/internal/adapter/dictionary"
	"github.com/xyuxu/xlens/internal/adapter/dnsx"
	"github.com/xyuxu/xlens/internal/adapter/fingerprintx"
	"github.com/xyuxu/xlens/internal/adapter/httpfuzz"
	"github.com/xyuxu/xlens/internal/adapter/httpx"
	"github.com/xyuxu/xlens/internal/adapter/katana"
	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/adapter/naabu"
	"github.com/xyuxu/xlens/internal/adapter/nuclei"
	"github.com/xyuxu/xlens/internal/adapter/pagefetch"
	"github.com/xyuxu/xlens/internal/adapter/runtimecrawl"
	"github.com/xyuxu/xlens/internal/adapter/subfinder"
	"github.com/xyuxu/xlens/internal/adapter/takeover"
	"github.com/xyuxu/xlens/internal/adapter/tlsx"
	"github.com/xyuxu/xlens/internal/adapter/urlhistory"
	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/capability/sensitive"
	"github.com/xyuxu/xlens/internal/config"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/fingerprint"
	"github.com/xyuxu/xlens/internal/dirs"
	"github.com/xyuxu/xlens/internal/enrich/cve"
	"github.com/xyuxu/xlens/internal/enrich/github"
	"github.com/xyuxu/xlens/internal/enrich/icp"
	"github.com/xyuxu/xlens/internal/enrich/monitor"
	"github.com/xyuxu/xlens/internal/logging"
	xlmcp "github.com/xyuxu/xlens/internal/mcp"
	"github.com/xyuxu/xlens/internal/rulesdata"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/rate"
	"github.com/xyuxu/xlens/internal/scanner/reduce"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/finding"
	"github.com/xyuxu/xlens/internal/service/notify"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/pagewatch"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/realtime"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
	sensrules "github.com/xyuxu/xlens/internal/service/sensitive"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/version"
	"github.com/xyuxu/xlens/internal/webui"
)

func main() {
	// Web-only product (P4): a bare invocation serves the web console —
	// no subcommand dance. Explicit subcommands stay for the auxiliary
	// modes (mcp stdio, user management, schema initialization).
	switch {
	case len(os.Args) < 2:
		if err := runServe(nil); err != nil {
			fmt.Fprintln(os.Stderr, "xlens:", err)
			os.Exit(1)
		}
		return
	case os.Args[1] == "web":
		if err := runServe(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "xlens:", err)
			os.Exit(1)
		}
	case os.Args[1] == "mcp":
		runMCP(os.Args[2:])
	case os.Args[1] == "init":
		runInit(os.Args[2:])
	case os.Args[1] == "backup":
		runBackup(os.Args[2:])
	case os.Args[1] == "restore":
		runRestore(os.Args[2:])
	case os.Args[1] == "version":
		fmt.Println("xlens", version.Version)
	case strings.HasPrefix(os.Args[1], "-"):
		// Flags without a subcommand: web mode (e.g. xlens --data-dir /x).
		if err := runServe(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "xlens:", err)
			os.Exit(1)
		}
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: xlens [flags]           # bare/flags-only: run the web console")
	fmt.Fprintln(os.Stderr, "       xlens <sub> [flags]      # subcommand modes")
	fmt.Fprintln(os.Stderr, "  web      browser mode: REST + SSE + MCP + embedded console (the default)")
	fmt.Fprintln(os.Stderr, "  mcp      serve MCP over stdio (local agent usage)")
	fmt.Fprintln(os.Stderr, "  init     initialize the PostgreSQL schema and exit")
	fmt.Fprintln(os.Stderr, "  backup   online pg_dump backup: --output FILE")
	fmt.Fprintln(os.Stderr, "  restore  offline pg_restore: --input FILE (server must be stopped)")
	fmt.Fprintln(os.Stderr, "  version  print the version")
	fmt.Fprintln(os.Stderr, "web flags: --port N (listen port)  --host H (bind host, e.g. 0.0.0.0)")
	fmt.Fprintln(os.Stderr, "           --data-dir DIR (root containing data/; config at DIR/data/config.yaml)")
}

// boot assembles the runtime environment: resolve the directory layout
// (explicit root > portable marker > executable-side default > platform
// fallback), load or generate <data>/config.yaml, and start dual-writer
// (stderr + rotating file) logging. args is the flag slice of the running
// mode (may be nil for the bare web run).
//
// The config file location is fixed at <data>/config.yaml; there is no
// alternate path.
func registerBootFlags(fs *flag.FlagSet) (dataDir *string) {
	dataDir = fs.String("data-dir", "", "root containing data/ (config at DIR/data/config.yaml; default: executable directory)")
	return dataDir
}

func boot(fs *flag.FlagSet, args []string) (*config.Config, *dirs.Layout, *slog.Logger, func()) {
	dataDirFlag := registerBootFlags(fs)
	_ = fs.Parse(args)

	layout, err := dirs.Resolve(*dataDirFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dirs error:", err)
		fmt.Fprintln(os.Stderr, "hint: no root needed — point the data root at a writable directory,")
		fmt.Fprintln(os.Stderr, "      e.g.  xlens --data-dir /www/xlens")
		os.Exit(1)
	}

	// Config location is fixed: <data>/config.yaml.
	cfgPath := layout.ConfigPath()

	var c *config.Config
	if fileExists(cfgPath) {
		loaded, err := config.Load(cfgPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "config error:", err)
			os.Exit(1)
		}
		c = loaded
	} else {
		// First run: write the commented template into <data>/config.yaml.
		// The operator then edits that file in place.
		if err := config.WriteDefault(cfgPath); err == nil {
			fmt.Printf("xlens: 首次启动，已生成配置 %s\n", cfgPath)
			loaded, lerr := config.Load(cfgPath)
			if lerr != nil {
				fmt.Fprintln(os.Stderr, "config error:", lerr)
				os.Exit(1)
			}
			c = loaded
		} else if fileExists(cfgPath) {
			// Another first boot won the O_EXCL creation race. Always load the
			// winning file.
			loaded, lerr := config.Load(cfgPath)
			if lerr != nil {
				fmt.Fprintln(os.Stderr, "config error:", lerr)
				os.Exit(1)
			}
			c = loaded
		} else {
			fmt.Fprintf(os.Stderr, "xlens: 配置生成失败（%v），使用内置默认值（本次运行无 yaml 文件）\n", err)
			fmt.Fprintf(os.Stderr, "hint: 数据目录不可写 —— 用可写目录重跑： xlens --data-dir /www/xlens\n")
			loaded, lerr := config.Load("")
			if lerr != nil {
				fmt.Fprintln(os.Stderr, "config error:", lerr)
				os.Exit(1)
			}
			c = loaded
		}
	}

	if err := layout.Ensure(); err != nil {
		fmt.Fprintln(os.Stderr, "dirs error:", err)
		fmt.Fprintln(os.Stderr, "hint: no root needed — point the data root at a writable directory,")
		fmt.Fprintln(os.Stderr, "      e.g.  xlens --data-dir /www/xlens")
		os.Exit(1)
	}
	// nuclei reads NUCLEI_CONFIG_DIR from the process environment; pin it to
	// the resolved cache directory so runtime state stays inside the portable
	// tree. This is internal wiring, not user configuration.
	nucleiDir := filepath.Join(layout.Cache, "nuclei")
	_ = os.MkdirAll(nucleiDir, 0o755)
	_ = os.Setenv("NUCLEI_CONFIG_DIR", nucleiDir)

	log, closeLog := setupLog(c, layout)
	warnPrivatePermissions(log, cfgPath, filepath.Join(layout.Logs, "xlens.log"))
	return c, layout, log, closeLog
}

func fileExists(path string) bool {
	st, err := os.Stat(path) //nolint:gosec // config lookup, not user-supplied content
	return err == nil && !st.IsDir()
}

func requireDSN(c *config.Config) (string, error) {
	// PostgreSQL is the only storage engine XLens supports. The DSN is
	// generated from database.host/port/user/password/dbname unless a raw
	// database.dsn is provided.
	dsn := c.Database.ConnectionString()
	if strings.TrimSpace(dsn) == "" {
		return "", fmt.Errorf("database is not configured; set database.host/user/password/dbname (or a raw database.dsn) in config.yaml")
	}
	return dsn, nil
}

// setupLog builds the process logger: console (stderr — stdout may carry the
// stdio MCP protocol) plus a rotating file at <logs>/xlens.log (ADR 0007).
func setupLog(c *config.Config, layout *dirs.Layout) (*slog.Logger, func()) {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	switch c.Log.Level {
	case "debug":
		opts.Level = slog.LevelDebug
	case "warn":
		opts.Level = slog.LevelWarn
	}

	writers := []io.Writer{os.Stderr}
	closeFn := func() {}
	if layout != nil && layout.Logs != "" {
		if rot, err := logging.NewRotator(layout.Logs, "xlens.log"); err == nil {
			writers = append(writers, rot)
			closeFn = func() {
				if err := rot.Close(); err != nil {
					fmt.Fprintf(os.Stderr, "xlens: close log: %v\n", err)
				}
			}
		} else {
			fmt.Fprintf(os.Stderr, "xlens: 日志文件不可用（%v），仅输出到控制台\n", err)
		}
	}
	var handler slog.Handler
	if c.Log.Format == "json" {
		handler = slog.NewJSONHandler(io.MultiWriter(writers...), opts)
	} else {
		handler = slog.NewTextHandler(io.MultiWriter(writers...), opts)
	}
	logger := slog.New(handler)
	slog.SetDefault(logger)
	return logger, closeFn
}

func runInit(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	c, _, log, closeLog := boot(fs, args)
	defer closeLog()
	dsn, err := requireDSN(c)
	if err != nil {
		log.Error("database configuration", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := storage.InitSchema(ctx, dsn); err != nil {
		log.Error("schema initialization failed", "err", err)
		os.Exit(1)
	}
	log.Info("schema initialized")
}

func runBackup(args []string) {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	output := fs.String("output", "", "new pg_dump archive (default: <data>/backups/xlens-TIMESTAMP.dump)")
	c, layout, log, closeLog := boot(fs, args)
	defer closeLog()
	dsn, err := requireDSN(c)
	if err != nil {
		log.Error("database configuration", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	destination := *output
	if destination == "" {
		destination = filepath.Join(layout.Data, "backups", "xlens-"+time.Now().UTC().Format("20060102-150405")+".dump")
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		log.Error("resolve backup path", "err", err)
		os.Exit(1)
	}
	if err := storage.Backup(ctx, dsn, destination); err != nil {
		log.Error("backup failed", "err", err)
		os.Exit(1)
	}
	log.Info("backup verified", "output", destination)
}

func runRestore(args []string) {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	input := fs.String("input", "", "verified pg_dump archive to restore")
	c, layout, log, closeLog := boot(fs, args)
	defer closeLog()
	if *input == "" {
		log.Error("restore requires --input FILE")
		os.Exit(2)
	}
	dsn, err := requireDSN(c)
	if err != nil {
		log.Error("database configuration", "err", err)
		os.Exit(1)
	}
	lock, err := dirs.AcquireInstanceLock(layout.Data)
	if err != nil {
		log.Error("restore requires the XLens server to be stopped", "err", err)
		os.Exit(1)
	}
	defer func() { _ = lock.Close() }()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// PostgreSQL cannot atomically roll back a pg_restore after the fact; take
	// a fresh pre-restore dump so the operator has a rollback artifact.
	rollback := filepath.Join(layout.Data, "backups", "xlens-pre-restore-"+time.Now().UTC().Format("20060102-150405")+".dump")
	if err := storage.Backup(ctx, dsn, rollback); err != nil {
		log.Error("pre-restore backup failed; refusing to restore", "err", err)
		os.Exit(1)
	}
	if _, err := storage.RestoreOffline(ctx, dsn, *input); err != nil {
		log.Error("restore failed", "err", err, "rollback", rollback)
		os.Exit(1)
	}
	log.Info("restore completed", "database", "postgres", "previous_database", rollback)
}

// runtime is the fully assembled in-process Scanner Platform (MVP: control
// plane + worker plane in one binary, architecture §2). Shared by serve
// (REST/SSE + streamable-HTTP MCP) and the stdio MCP subcommand.
type runtime struct {
	svc       *service.Services
	authSvc   *auth.Service
	mcpTokens *auth.MCPTokenService
	mcpPolicy *xlmcp.Policy
	wpool     *worker.Pool
	// workerSettings hot-resizes the live worker pool (/settings/workers);
	// it is loaded from persisted settings before the pool starts.
	workerSettings *platform.WorkerSettingsService
	// execCount is the number of wired executors (capabilities), used only
	// for boot/ready log lines.
	execCount   int
	rateCtl     *rate.Controller
	background  *orchestration.Background
	schedulerUp *atomic.Bool
	closeFns    []func()
}

// buildRuntime wires storage, rate, planner, queue, executors (real PD
// adapters behind typed executors), emit factory, scheduler and worker pool,
// then starts the background loops.
func buildRuntime(ctx context.Context, c *config.Config, layout *dirs.Layout, log *slog.Logger) (*runtime, error) {
	instanceLock, err := dirs.AcquireInstanceLock(layout.Data)
	if err != nil {
		return nil, err
	}
	dsn, err := requireDSN(c)
	if err != nil {
		_ = instanceLock.Close()
		return nil, err
	}
	privatePaths := []string{filepath.Join(layout.Data, "auth-secret")}
	warnPrivatePermissions(log, privatePaths...)
	db, err := storage.ConnectWithOptions(ctx, dsn, storage.ConnectOptions{
		MaxOpenConns:    c.Database.MaxOpenConns,
		MaxIdleConns:    c.Database.MaxIdleConns,
		ConnMaxLifetime: c.Database.ConnMaxLifetime,
	})
	if err != nil {
		_ = instanceLock.Close()
		return nil, fmt.Errorf("connect database: %w", err)
	}
	if err := storage.InitSchema(ctx, dsn); err != nil {
		_ = db.Close()
		_ = instanceLock.Close()
		return nil, fmt.Errorf("initialize schema: %w", err)
	}
	store := storage.NewStore(db)
	background := orchestration.NewBackground(ctx, log)
	backgroundCtx := background.Context()

	rateCtl := rate.New(rateConfig(c))
	background.Go("rate bucket sweeper", func(taskCtx context.Context) { sweepRateBuckets(taskCtx, rateCtl, log) })
	background.Go("event retention", func(taskCtx context.Context) { pruneEvents(taskCtx, store, c, log) })

	pl := planner.New(mapcidr.New())
	attemptBudgets := make(map[string]int, len(c.Engine.Capabilities))
	for name, capabilityConfig := range c.Engine.Capabilities {
		attemptBudgets[name] = capabilityConfig.MaxAttempts
	}
	q := queue.New(store,
		queue.WithLeaseTTL(60*time.Second),
		queue.WithMaxAttempts(c.Engine.DefaultMaxAttempts),
		queue.WithCapabilityMaxAttempts(attemptBudgets),
	)
	findings := count.NewStageFindings()
	reg := cancel.New()
	sch := scheduler.New(store, q, scheduler.Config{}, log).
		WithCancels(reg).
		WithFindings(findings)

	// AS pre-resolution (scan_asn): the asn adapter serves both the executor
	// and the service-side prefix expansion (architecture §8.6).
	asnAd, err := asn.New(asn.Config{}, log)
	if err != nil {
		log.Warn("asn resolver disabled", "err", err)
	}
	// Sensitive rule catalog rides the shared repo (no extra config); it
	// must exist before buildExecutors wires the sensitive_scan executor.
	sensitiveRules := sensrules.NewRuleService(store.SensitiveRuleRepo)
	// Page-watch domain (metadata + fetch history + triage state) is built
	// before the executors: the page_fetch executor needs its recorder
	// (watch resolution by project+URL), and service.New does not build it —
	// the same instance is later attached to svc.PageWatch so the REST
	// layer and the executor share one seam.
	pageWatchSvc := pagewatch.New(store.PageWatchRepo)
	// The dictionary service is built before the executors: the brute/fuzz
	// adapters consume it as their WordlistSource, and the REST layer shares
	// the same instance. Seeding happens below, once the rule bundle is
	// resolved.
	dictionarySvc := rules.NewDictionaryService(store.DictionaryRepo)
	execs, closers, vulnConfigured, vulnTemplateDirs, err2 := buildExecutors(c, layout, store, sensitiveEngineProvider{store: store, rules: sensitiveRules}, pageWatchRecorder{store: store, svc: pageWatchSvc}, rateCtl, asnAd, dictionarySvc, log)
	if err2 != nil {
		_ = background.Shutdown(5 * time.Second)
		rateCtl.Close()
		_ = db.Close()
		_ = instanceLock.Close()
		return nil, fmt.Errorf("build executors: %w", err2)
	}
	// Wire the available capabilities into the scheduler so optional stages
	// whose capability has no executor (e.g. fuzz disabled)
	// are auto-skipped instead of hanging the scan.
	sch.WithCapabilities(execCaps(execs))
	var asnResolver capability.ASNResolver
	if asnAd != nil {
		asnResolver = asnAd
	}
	emit := contract.NewEmitFactory(store, store, findings, log)

	// Account system (console login): static token stays the master/agent
	// credential; JWT sessions serve the web UI. Failure degrades gracefully
	// (accounts disabled, static token still works).
	var authSvc *auth.Service
	if secret, err := auth.LoadSecret(c.Auth.JWTSecret, layout.Data); err != nil {
		log.Warn("account system disabled (secret unavailable)", "err", err)
	} else if tm, err := auth.NewTokenManager(secret, c.Auth.AccessTTL, c.Auth.RefreshTTL); err != nil {
		log.Warn("account system disabled (token manager)", "err", err)
	} else {
		authSvc = auth.NewService(store, tm, log)
		if n, err := authSvc.Count(ctx); err == nil && n == 0 {
			log.Warn("no accounts yet — open the console and register the first admin (registration closes once a system_admin exists)")
		}
	}

	wpool := worker.New(q, execs, emit, worker.Config{
		Owner:    "xlens",
		Slots:    workerSlots(c, execs),
		LeaseTTL: 60 * time.Second,
	}, log).WithCancels(reg)

	// Worker slot hot-resize: load the persisted plan into the pool BEFORE it
	// starts (the pool remembers pre-Run targets), so a restart resumes the
	// operator's slot map. A corrupt/unsupported stored plan is a startup
	// failure — never silently fall back to defaults while the console shows
	// a plan the process is not running.
	workerSettings := platform.NewWorkerSettingsService(wpool, store)
	if _, err := workerSettings.Load(ctx); err != nil {
		_ = background.Shutdown(5 * time.Second)
		rateCtl.Close()
		for _, closeFn := range closers {
			closeFn()
		}
		_ = db.Close()
		_ = instanceLock.Close()
		return nil, fmt.Errorf("load worker settings: %w", err)
	}

	svc := service.New(store, store, store, pl, sch, asnResolver, log)
	svc.Scans.WithBackground(background)
	rtCfg := realtime.DefaultConfig()
	rtCfg.Store = store
	rtCfg.Log = log
	rtCfg.RootContext = ctx
	svc.Realtime = realtime.New(rtCfg)
	svc.Scans.WithOnScanChange(func(scanID, projectID string) {
		svc.Realtime.NotifyScanChanged(scanID)
		svc.Realtime.NotifyScopeChanged(projectID)
	})
	svc.Projects.WithOnProjectChange(func(projectID string) {
		svc.Realtime.NotifyScopeChanged(projectID)
	})
	sch.WithOnScanChange(func(scanID string) {
		svc.Realtime.NotifyScanChanged(scanID)
		svc.Realtime.NotifyScopeChanged("")
	})
	if svc.RuntimeConfig != nil {
		svc.RuntimeConfig.WithDefaultPreset(c.Policy.DefaultPreset)
	}
	// Sensitive rule catalog and page watches ride the shared repos; the
	// rule service was built before buildExecutors (the sensitive_scan
	// executor needs it). Nil-able services stay nil on minimal test
	// stores, where the REST layer answers 501.
	svc.SensitiveRules = sensitiveRules
	// The dictionary domain (fixed three dictionaries, entry-level CRUD) is
	// shared between the REST layer and the executors' wordlist source: one
	// service, one PostgreSQL entry store.
	svc.Dictionaries = dictionarySvc
	// The finding domain (shared triage + evidence bodies) rides the shared
	// finding repository.
	svc.Findings = finding.New(store.FindingRepo)
	// The page-watch service instance shared with the page_fetch executor's
	// recorder (built before the executors): same history, same triage, one
	// seam. The runner drives due watches through svc.Scans — there is no
	// second HTTP/job execution path.
	svc.PageWatch = pageWatchSvc
	if store.PageWatchRepo != nil && svc.Scans != nil {
		svc.PageWatchRunner = pagewatch.NewRunner(pageWatchSvc, svc.Scans, log)
	}
	svc.VulnConfigured = vulnConfigured
	svc.VulnTemplateDirs = vulnTemplateDirs
	svc.VulnTemplateRoot = filepath.Join(layout.Data, "nuclei")
	svc.System = platform.NewSystemService(db, "postgres", layout.Data, version.Version).WithVulnConfigured(vulnConfigured)
	svc.Fingerprints = rules.NewFingerprintService(store)
	reduce.SetTechnologyMatcher(svc.Fingerprints.Match)
	// Prime fresh deployments with Nuclei templates and fingerprints; custom
	// namespaces are preserved. Rule data is loaded from <data>/
	// (shipped in the portable release data bundle). Dictionary seeds are
	// replayed into PostgreSQL right after (DictionaryService.Seed).
	ruleLoader := rulesdata.New(layout.Data, log)
	fingerprint.SetRuleLoader(ruleLoader)
	httpfuzz.SetRuleLoader(ruleLoader)
	if counts, seedErr := rules.SeedBuiltinRuleAssets(backgroundCtx, ruleLoader, svc.VulnTemplateRoot, svc.CDNs, svc.Fingerprints); seedErr != nil {
		log.Warn("seed builtin rule assets", "counts", counts, "err", seedErr)
	} else if total := counts["nuclei"] + counts["fingerprints"] + counts["cdn"]; total > 0 {
		log.Info("synced builtin rule assets", "counts", counts)
	}
	// Seed the fixed dictionaries into PostgreSQL (entry-level store). A
	// fresh database gets the rule-data seeds; an existing one is never
	// replayed — operator content wins until an explicit Reset.
	if seeded, seedErr := dictionarySvc.Seed(backgroundCtx); seedErr != nil {
		log.Warn("seed builtin dictionaries", "err", seedErr)
	} else if len(seeded) > 0 {
		log.Info("seeded builtin dictionaries", "counts", seeded)
	}
	if svc.CDNs != nil {
		reduce.SetCDNMatcher(svc.CDNs.Match)
	}
	svc.Screenshots = scan.NewScreenshotService(store, store, store, svc.Scans, httpx.New(httpx.Config{}, log), layout.Data)
	svc.Projects.WithDeleteCleanup(func(ctx context.Context, projectID string) {
		if err := svc.Screenshots.DeleteProject(ctx, projectID); err != nil {
			log.Warn("delete project screenshots", "project", projectID, "err", err)
		}
	})
	sch.WithOnScanComplete(func(_ context.Context, scanID string) {
		background.Go("scan screenshots", func(taskCtx context.Context) {
			shotCtx, cancel := context.WithTimeout(taskCtx, 10*time.Minute)
			defer cancel()
			n, err := svc.Screenshots.CaptureScan(shotCtx, scanID, 12)
			if err != nil {
				log.Warn("scan screenshots failed", "scan", scanID, "err", err)
			} else if n > 0 {
				log.Info("scan screenshots captured", "scan", scanID, "count", n)
			}
		})
		// The page-watch runner settles the finished watch scan right away
		// instead of waiting for the next 30s tick (failed/cancelled scans
		// still settle on the tick — the hook only fires for completed
		// scans).
		if svc.PageWatchRunner != nil {
			background.Go("page watch settle", func(taskCtx context.Context) {
				if serr := svc.PageWatchRunner.SettleScan(taskCtx, scanID); serr != nil {
					log.Warn("page watch settle failed", "scan", scanID, "err", serr)
				}
			})
		}
	})
	if c.Enrich.ICP.Enabled {
		if client, err := icp.New(icp.Config{
			Proxy:           c.Enrich.ICP.Proxy,
			Proxies:         c.Enrich.ICP.Proxies,
			Interval:        c.Enrich.ICP.Interval,
			ProxiedInterval: c.Enrich.ICP.ProxiedInterval,
			Timeout:         c.Enrich.ICP.Timeout,
			WAFCooldown:     c.Enrich.ICP.WAFCooldown,
			MaxAttempts:     c.Enrich.ICP.MaxAttempts,
			UseLocalIPv6:    c.Enrich.ICP.UseLocalIPv6,
		}); err != nil {
			log.Warn("ICP lookup disabled", "err", err)
		} else {
			svc.ICPLookup = client
			if ts, ok := any(store).(icp.TaskStore); ok {
				svc.ICP = platform.NewICPTaskService(client, ts, log)
				if err := svc.ICP.Recover(backgroundCtx); err != nil {
					log.Warn("recover ICP tasks", "err", err)
				}
			}
		}
	}
	ghToken := c.Enrich.GitHub.Token
	cveKey := c.Enrich.CVE.APIKey
	svc.GitHub = github.New(github.Config{
		Token:   ghToken,
		BaseURL: c.Enrich.GitHub.BaseURL,
		Timeout: c.Enrich.GitHub.Timeout,
	})
	svc.CVE = cve.New(cve.Config{
		APIKey:  cveKey,
		BaseURL: c.Enrich.CVE.BaseURL,
		Timeout: c.Enrich.CVE.Timeout,
	})
	if ss, ok := any(store).(contract.SettingsStore); ok {
		svc.Enrichment = platform.NewEnrichmentService(ss, svc.GitHub, svc.CVE)
		if ec, err := svc.Enrichment.Config(ctx); err == nil {
			changed := false
			if ec.GitHubToken == "" && ghToken != "" {
				ec.GitHubToken, changed = ghToken, true
			}
			if ec.CVEAPIKey == "" && cveKey != "" {
				ec.CVEAPIKey, changed = cveKey, true
			}
			if changed {
				_, _ = svc.Enrichment.Update(ctx, ec)
			}
			if ec.GitHubToken != "" {
				svc.GitHub.SetToken(ec.GitHubToken)
			}
			if ec.CVEAPIKey != "" {
				svc.CVE.SetAPIKey(ec.CVEAPIKey)
			}
		}
	}
	if ms, ok := any(store).(monitor.Store); ok {
		svc.IntelMonitors = platform.NewIntelMonitorService(ms, svc.GitHub, svc.CVE, log)
		background.Go("intelligence monitors", svc.IntelMonitors.Run)
	}
	if ns, ok := any(store).(model.NotifyStore); ok {
		svc.Notifications = notify.NewNotificationService(ns, store, svc.Scans, c.Notify.ConsoleURL, log).WithAudit(svc.Audit)
		background.Go("notifications", svc.Notifications.Run)
		if svc.IntelMonitors != nil {
			svc.IntelMonitors.WithNotify(svc.Notifications.NotifyIntel)
		}
	}
	if svc.Schedules != nil {
		background.Go("schedules", func(taskCtx context.Context) { runSchedules(taskCtx, svc.Schedules, log) })
	}
	// Page-watch automation: watches whose next_run_at is due are fired as
	// normal page_watch scans through svc.Scans. The first tick runs
	// immediately so boot settles leftovers (stuck claims, finished scans
	// no hook ever saw) without waiting a full interval.
	if svc.PageWatchRunner != nil {
		background.Go("page watch runner", svc.PageWatchRunner.Run)
	}
	// Page-watch retention rides the same janitor cadence as scan events
	// (boot + every 6h; events.retention_days = 0 disables). Nil service
	// (minimal test stores) stays a no-op.
	if svc.PageWatch != nil {
		background.Go("page watch retention", func(taskCtx context.Context) {
			prunePageWatches(taskCtx, svc.PageWatch, c, log)
		})
	}

	mcpTokens := auth.NewMCPTokenService(store)
	mcpPolicy := xlmcp.NewPolicy(svc)

	schedulerUp := &atomic.Bool{}
	schedulerUp.Store(true)
	background.Go("scheduler", func(taskCtx context.Context) {
		defer schedulerUp.Store(false)
		if err := sch.Run(taskCtx); err != nil && !errors.Is(err, context.Canceled) {
			log.Error("scheduler stopped", "err", err)
		}
	})
	// The lease reaper reclaims jobs whose worker died (crash, SIGKILL,
	// hung executor): without it a restart leaves zombie leases that starve
	// their stage forever.
	background.Go("lease reaper", func(taskCtx context.Context) { q.RunReaper(taskCtx, queue.DefaultReapInterval, log) })
	background.Go("worker pool", func(taskCtx context.Context) { _ = wpool.Run(taskCtx) })

	return &runtime{
		svc:            svc,
		authSvc:        authSvc,
		mcpTokens:      mcpTokens,
		mcpPolicy:      mcpPolicy,
		wpool:          wpool,
		workerSettings: workerSettings,
		execCount:      len(execs),
		rateCtl:        rateCtl,
		background:     background,
		schedulerUp:    schedulerUp,
		closeFns: append([]func(){func() { _ = db.Close() }}, append(closers, func() {
			if err := instanceLock.Close(); err != nil {
				log.Warn("release data directory lock", "err", err)
			}
		})...),
	}, nil
}

func (rt *runtime) close(log *slog.Logger) error {
	if rt.svc != nil && rt.svc.Realtime != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := rt.svc.Realtime.Shutdown(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("realtime shutdown: %w", err)
		}
	}
	if err := rt.background.Shutdown(15 * time.Second); err != nil {
		// Keep the DB open when work is still live: closing it here would only
		// replace a visible drain failure with misleading sql.ErrClosed errors.
		return err
	}
	if rt.svc != nil && rt.svc.ICP != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := rt.svc.ICP.Shutdown(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("ICP shutdown: %w", err)
		}
	}
	rt.rateCtl.Close()
	for _, fn := range rt.closeFns {
		fn()
	}
	return nil
}

// runServe assembles the runtime and serves REST/SSE + streamable-HTTP MCP
// on one port with one Bearer token (M4 + M5).
func runServe(args []string) (retErr error) {
	fs := flag.NewFlagSet("web", flag.ExitOnError)
	// Spring-Boot-style boot overrides, parsed together with --data-dir
	// (registered before boot parses the shared slice).
	portFlag := fs.Int("port", 0, "listen port override (bind host stays from the listen config)")
	hostFlag := fs.String("host", "", "listen host override (e.g. 0.0.0.0 for direct access)")
	c, layout, log, closeLog := boot(fs, args)
	defer closeLog()
	// The effective layout (Spring-Boot-style visibility): where the config
	// file and data live for this boot.
	log.Info("xlens boot", "config", layout.ConfigPath(), "data_dir", layout.Data, "logs", layout.Logs)
	if *portFlag != 0 || *hostFlag != "" {
		if *portFlag < 1 || *portFlag > 65535 {
			return fmt.Errorf("invalid --port (1-65535): %d", *portFlag)
		}
		host, port, err := net.SplitHostPort(c.Listen)
		if err != nil { // malformed listen config: fall back to sane parts
			host, port = "127.0.0.1", "8080"
		}
		if *hostFlag != "" {
			host = *hostFlag
		}
		if *portFlag != 0 {
			port = strconv.Itoa(*portFlag)
		}
		c.Listen = net.JoinHostPort(host, port)
		log.Info("listen override", "addr", c.Listen)
	}
	// Gin is driven by XLens config only: release mode unless log.level=debug.
	if strings.EqualFold(c.Log.Level, "debug") {
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	rt, err := buildRuntime(ctx, c, layout, log)
	if err != nil {
		return fmt.Errorf("startup: %w", err)
	}
	runtimeClosed := false
	defer func() {
		if runtimeClosed {
			return
		}
		runtimeClosed = true
		if err := rt.close(log); err != nil {
			log.Error("runtime shutdown", "err", err)
			if retErr == nil {
				retErr = err
			}
		}
	}()
	if !loopbackListen(c.Listen) && rt.authSvc == nil {
		return fmt.Errorf("refusing non-loopback listen without available account authentication")
	}
	if rt.authSvc == nil {
		// Loopback but no account system: the API would enter anonymous
		// permissive mode, but the embedded console cannot log in (login
		// returns 404, getUserInfo returns 401). Rather than leave the
		// console locked at the login page with no way in, fail fast so
		// the operator fixes the secret instead of debugging a half-broken
		// UI.
		return fmt.Errorf("account system unavailable (auth secret load failed); the console cannot log in without it — check the auth.jwt_secret config or the data directory permissions")
	}

	httpAuth := api.NewHTTPAuthGate(rt.svc.RuntimeSettings(), rt.authSvc)
	router := gin.New()
	router.Use(gin.Recovery(), limitRequestBodies(maxHTTPRequestBodyBytes), api.SecurityHeaders(), httpAuth.Middleware())
	api.New(rt.svc, rt.authSvc).WithBackground(rt.background).WithMCPTokens(rt.mcpTokens).WithMCPPolicy(rt.mcpPolicy).WithWorkerSettings(rt.workerSettings).WithHTTPAuth(httpAuth).Mount(router)
	// Embedded Vue console (same-origin; `make release` bakes the real build).
	if webui.Placeholder() {
		log.Info("web console not embedded in this build", "hint", "make release")
	}
	webui.Mount(router)
	health := func(gc *gin.Context) {
		gc.JSON(http.StatusOK, gin.H{"status": "ok", "version": version.Version})
	}
	ready := func(gc *gin.Context) {
		if !rt.schedulerUp.Load() {
			gc.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready", "version": version.Version, "error": "scheduler is not running"})
			return
		}
		checkCtx, cancel := context.WithTimeout(gc.Request.Context(), 2*time.Second)
		defer cancel()
		status, err := rt.svc.System.Health(checkCtx)
		if err != nil {
			log.Warn("readiness check failed", "err", err)
			gc.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready", "version": version.Version, "error": "persistence is not ready"})
			return
		}
		gc.JSON(http.StatusOK, gin.H{"status": "ok", "version": version.Version, "health": status})
	}
	router.GET("/health", health) // liveness: process and HTTP loop only
	router.GET("/health/ready", ready)
	router.GET("/api/v1/health", ready)

	// MCP streamable HTTP on the same port and the same Bearer authentication
	// (architecture §11; stdio is the only auth-exempt transport, §15.5).
	// /mcp/core is the six-tool recon task surface; /mcp retains all
	// power-user tools for existing integrations.
	mountMCP := func(path string, handler http.Handler) {
		router.Any(path, func(gc *gin.Context) {
			// Browser HTML navigations belong to the Soybean console; MCP stream
			// requests (GET text/event-stream and JSON-RPC POSTs) use the protocol
			// handler below. Both share one URL without breaking the SPA route.
			if gc.Request.Method == http.MethodGet && strings.Contains(gc.GetHeader("Accept"), "text/html") && !strings.Contains(gc.GetHeader("Accept"), "text/event-stream") {
				webui.ServeIndex(gc)
				return
			}
			if !rt.mcpTokens.Enabled() {
				gc.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "MCP service is disabled"})
				return
			}
			p := auth.MCPPrincipal(gc.GetHeader("Authorization"), rt.authSvc, rt.mcpTokens)
			if p == nil {
				gc.Header("WWW-Authenticate", "Bearer")
				gc.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
			// Propagate the MCP actor into the tool-call context so
			// service-level audit records (scope/egress/delete) are
			// attributed (批次 5): agent / mcp:<name> / console user.
			kind := audit.KindAgent
			if !p.IsAgent {
				kind = audit.KindUser
			}
			ctx := auth.WithMCPPrincipal(gc.Request.Context(), p)
			ctx = audit.WithActor(ctx, p.Username, kind)
			gc.Request = gc.Request.WithContext(ctx)
			handler.ServeHTTP(gc.Writer, gc.Request)
		})
	}
	mountMCP("/mcp", xlmcp.HTTPHandlerWithPolicy(rt.svc, version.Version, rt.mcpPolicy))
	mountMCP("/mcp/core", xlmcp.CoreHTTPHandlerWithPolicy(rt.svc, version.Version, rt.mcpPolicy))

	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           router,
		ReadHeaderTimeout: 30 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No global WriteTimeout: SSE responses are intentionally long-lived.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	listener, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", c.Listen, err)
	}
	serveErrors := make(chan error, 1)
	go func() {
		log.Info("xlens listening", "addr", c.Listen, "version", version.Version,
			"capabilities", rt.execCount, "workers", rt.wpool.Capabilities())
		serveErrors <- srv.Serve(listener)
	}()

	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case err := <-serveErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	}
	// Release long-lived SSE handlers first so http.Server.Shutdown can
	// drain promptly; Shutdown is idempotent and bounded.
	if rt.svc != nil && rt.svc.Realtime != nil {
		streamCtx, streamCancel := context.WithTimeout(context.Background(), 15*time.Second)
		_ = rt.svc.Realtime.Shutdown(streamCtx)
		streamCancel()
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		_ = srv.Close()
		return fmt.Errorf("http shutdown: %w", err)
	}
	runtimeClosed = true
	if err := rt.close(log); err != nil {
		return fmt.Errorf("runtime shutdown: %w", err)
	}
	log.Info("stopped")
	return nil
}

// runMCP serves the same platform over MCP stdio (local agent usage, no
// authentication per architecture §15.5).
func runMCP(args []string) {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	c, layout, log, closeLog := boot(fs, args)
	defer closeLog()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	rt, err := buildRuntime(ctx, c, layout, log)
	if err != nil {
		log.Error("startup", "err", err)
		os.Exit(1)
	}
	defer func() {
		if err := rt.close(log); err != nil {
			log.Error("runtime shutdown", "err", err)
		}
	}()

	log.Info("xlens mcp (stdio) ready", "capabilities", rt.execCount)
	if err := xlmcp.ServeStdioWithPolicy(ctx, rt.svc, version.Version, rt.mcpPolicy); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("mcp stdio", "err", err)
		os.Exit(1)
	}
	log.Info("stopped")
}

const maxHTTPRequestBodyBytes = 2 << 20

type limitedRequestBody struct {
	io.ReadCloser
	ginContext *gin.Context
}

func (b *limitedRequestBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		b.ginContext.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request body too large"})
	}
	return n, err
}

// limitRequestBodies bounds every REST/MCP mutation before JSON decoding. SSE
// GET streams have no request body and keep their normal long-lived lifecycle.
func limitRequestBodies(maxBytes int64) gin.HandlerFunc {
	return func(gc *gin.Context) {
		if gc.Request.Body == nil || maxBytes <= 0 {
			gc.Next()
			return
		}
		if gc.Request.ContentLength > maxBytes {
			gc.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request body too large"})
			return
		}
		gc.Request.Body = &limitedRequestBody{
			ReadCloser: http.MaxBytesReader(gc.Writer, gc.Request.Body, maxBytes),
			ginContext: gc,
		}
		gc.Next()
	}
}

func loopbackListen(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func warnPrivatePermissions(log *slog.Logger, paths ...string) {
	for _, issue := range dirs.CheckPrivatePermissions(paths...) {
		log.Warn("sensitive file permissions are broader than 0600; XLens will not chmod an existing file",
			"path", issue.Path, "mode", fmt.Sprintf("%#o", issue.Mode.Perm()), "hint", "restrict it to the XLens service account")
	}
}

// weakPasswordSource adapts the platform dictionary service to the brutusx
// credential seam: the brute engine reads the fixed "weak-password" family.
type weakPasswordSource struct{ src dictionary.WordlistSource }

func (w weakPasswordSource) CredentialLists(ctx context.Context) ([]string, []string, error) {
	return w.src.Credentials(ctx, dictionary.DictionaryWeakPassword)
}

// buildExecutors wires the PD adapters behind typed executors with base
// queries derived from the platform config. PD parameters never cross this
// boundary (architecture §12). asnAd is shared with the service layer (AS
// pre-resolution for scan_asn). dictSrc is the platform dictionary service:
// the brute/fuzz adapters pull their wordlists from the PostgreSQL
// dictionary store at job start.
func buildExecutors(c *config.Config, layout *dirs.Layout, outputs exec.OutputStore, sensitiveProvider capability.SensitiveEngineProvider, pageWatchRec capability.PageWatchRecorder, rateCtl *rate.Controller, asnAd *asn.Adapter, dictSrc dictionary.WordlistSource, log *slog.Logger) (map[string]model.Executor, []func(), bool, []string, error) {
	var closers []func()

	subAd := subfinder.New(subfinder.Config{
		Sources:        c.Adapters.Subfinder.Sources,
		ExcludeSources: c.Adapters.Subfinder.ExcludeSources,
	}, log)
	dnsAd, err := dnsx.New(dnsx.Config{
		Resolvers:   c.Adapters.DNSX.Resolvers,
		Concurrency: c.Adapters.DNSX.Concurrency,
		MaxRetries:  c.Adapters.DNSX.MaxRetries,
		Timeout:     c.Adapters.DNSX.Timeout,
	}, log)
	if err != nil {
		return nil, nil, false, nil, err
	}
	// Pure-Go bulk accelerator (replaces the external massdns binary):
	// batches ≥ 200 names are resolved by an in-process worker pool, hits
	// are enriched natively. No external binary to install or validate.
	bulkResolver := bulkdns.New(log, c.Adapters.DNSX.BulkConcurrency)
	if len(c.Adapters.DNSX.Resolvers) == 0 {
		// Zero-paid, region-agnostic default: resolve large brute batches
		// against a China-first public resolver pool over UDP/53 (mirrors
		// ARL-Next's dicts/dnsserver.txt) instead of the overseas DoH
		// endpoints (dns.google / cloudflare-dns), which are unreachable on
		// many networks (e.g. mainland China) and silently starved the whole
		// discovery chain. DoH stays available as an explicit opt-in via
		// WithDNSOverHTTPS and a configured adapters.dnsx.resolvers.
		bulkResolver.WithPublicResolvers()
	}
	dnsAd.WithAccelerator(bulkResolver, 200)
	httpAd := httpx.New(httpx.Config{}, log)
	tlsAd, err := tlsx.New(tlsx.Config{}, log)
	if err != nil {
		return nil, nil, false, nil, err
	}
	portAd := naabu.New(naabu.Config{
		ScanType: c.Adapters.Naabu.ScanMode,
		Rate:     c.Adapters.Naabu.Rate,
		Retries:  c.Adapters.Naabu.Retries,
		Timeout:  c.Adapters.Naabu.Timeout,
	}, log)
	fpAd := fingerprintx.New(fingerprintx.Config{}, log)
	crawlAd := katana.New(katana.Config{
		DefaultDepth:      c.Adapters.Katana.Depth,
		Concurrency:       c.Adapters.Katana.Concurrency,
		RateLimit:         c.Adapters.Katana.RateLimit,
		Timeout:           c.Adapters.Katana.Timeout,
		KnownFiles:        c.Adapters.Katana.KnownFiles,
		FormExtraction:    c.Adapters.Katana.FormExtraction,
		ScrapeJSResponses: c.Adapters.Katana.ScrapeJSResponses,
		JSLuice:           c.Adapters.Katana.JSLuice,
		AutomaticFormFill: c.Adapters.Katana.AutomaticFormFill,
		MaxPages:          c.Adapters.Katana.MaxPages,
		MaxResults:        c.Adapters.Katana.MaxResults,
		MaxBodyBytes:      c.Adapters.Katana.MaxBodyBytes,
	}, log)
	runtimeAd := runtimecrawl.New(runtimecrawl.Config{ChromePath: c.Adapters.RuntimeCrawl.ChromePath}, log)
	templateDirs, vulnConfigured := resolveNucleiTemplateDirs(c, layout, log)
	vulnAd := nuclei.New(nuclei.Config{
		TemplateDirs:         templateDirs,
		Severities:           c.Adapters.Nuclei.Severities,
		Tags:                 c.Adapters.Nuclei.Tags,
		TemplateThreads:      c.Adapters.Nuclei.TemplateThreads,
		HostThreads:          c.Adapters.Nuclei.HostThreads,
		Timeout:              c.Adapters.Nuclei.Timeout,
		RestrictLocalNetwork: c.Adapters.Nuclei.RestrictLocalNetwork,
		DefaultTemplateRoot:  filepath.Join(layout.Data, "nuclei"),
	}, log)
	closers = append(closers, vulnAd.Close)
	// Brute force is pure-Go word×root dictionary expansion (CGO_ENABLED=0,
	// no permutation engine on the default path). The dictionary wrapper
	// injects the platform "subdomain-brute" dictionary (PostgreSQL entries)
	// on every job; an empty dictionary skips the stage naturally.
	genAd := dictionary.NewGenerator(dictionary.NewBrute(log), dictSrc)
	extractAd := apiextract.New(apiextract.Config{}, log)
	// In-process directory/content fuzzer (no external binary, no operator
	// knobs): fixed bounded profile. The dictionary wrapper injects the
	// platform "web-dir" dictionary; the adapter keeps its seed fallback.
	fuzzAd := dictionary.NewFuzzer(httpfuzz.New(httpfuzz.Config{}, log), dictSrc)
	// Weak-password credential brute (praetorian-inc/brutus engine). The
	// adapter loads the platform "weak-password" dictionary per job; the
	// stage stays Optional and policy-gated (capability.bruteforce.enabled,
	// default false) and skips naturally when the dictionary is empty.
	bruteAd := brutusx.New(brutusx.Config{}, weakPasswordSource{src: dictSrc}, log)

	// Base queries translate platform config into capability semantics; the
	// per-stage policy snapshot governs scheduling (concurrency/batch) on the
	// worker side.
	resolveExec := executionConfig(c, "resolve", 0)
	resolveExec.Concurrency = c.Adapters.DNSX.Concurrency
	portExec := executionConfig(c, "port_scan", c.Adapters.Naabu.Timeout)
	portExec.PPS = c.Adapters.Naabu.Rate
	// Resolve the port coverage once at boot: explicit ports/topPorts win,
	// else the port_preset (common/top-1000/full/custom) picks the default.
	// Before this resolution naabu fell back to its hardcoded 80,443, leaving
	// the network/full discovery strategies blind to real attack surface.
	resolvedPorts, resolvedTopPorts := policy.ResolvePortPreset(
		c.Adapters.Naabu.PortPreset, c.Adapters.Naabu.Ports, c.Adapters.Naabu.TopPorts)
	execs := map[string]model.Executor{
		"subdomain": exec.Subdomain(subAd, exec.SubdomainQuery(executionConfig(c, "subdomain", 0), policy.SubdomainOptions{
			Sources: c.Adapters.Subfinder.Sources,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"resolve": exec.Resolve(dnsAd, exec.ResolveQuery(resolveExec, policy.DNSOptions{
			Resolvers: c.Adapters.DNSX.Resolvers,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"generate": exec.Generate(genAd, exec.GeneratorQuery(executionConfig(c, "generate", 0), policy.BruteforceOptions{})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"port_scan": exec.Port(portAd, exec.PortQuery(portExec, policy.PortOptions{
			Mode:     c.Adapters.Naabu.ScanMode,
			Ports:    resolvedPorts,
			TopPorts: resolvedTopPorts,
		})).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassPPS),
		"http_probe": exec.HTTP(httpAd, exec.HTTPQuery(executionConfig(c, "http_probe", 0), policy.HTTPOptions{})).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"tls_inspect": exec.TLS(tlsAd, exec.TLSQuery(executionConfig(c, "tls_inspect", 0), policy.TLSOptions{})).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"service_fingerprint": exec.Fingerprint(fpAd, exec.FingerprintQuery(executionConfig(c, "service_fingerprint", 0))).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"crawl": exec.Crawl(crawlAd, exec.CrawlQuery(executionConfig(c, "crawl", c.Adapters.Katana.Timeout), policy.CrawlOptions{
			Depth:          c.Adapters.Katana.Depth,
			RateLimit:      c.Adapters.Katana.RateLimit,
			KnownFiles:     c.Adapters.Katana.KnownFiles,
			FormExtraction: c.Adapters.Katana.FormExtraction,
			JSExtract:      c.Adapters.Katana.ScrapeJSResponses,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"runtime_crawl": exec.RuntimeCrawl(runtimeAd, exec.CrawlQuery(executionConfig(c, "crawl", c.Adapters.Katana.Timeout), policy.CrawlOptions{
			Depth:          c.Adapters.Katana.Depth,
			RateLimit:      c.Adapters.Katana.RateLimit,
			FormExtraction: c.Adapters.Katana.FormExtraction,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"vuln_scan": exec.VulnScan(vulnAd, exec.VulnScanQuery(executionConfig(c, "vuln_scan", c.Adapters.Nuclei.Timeout), policy.VulnOptions{
			Tags:         c.Adapters.Nuclei.Tags,
			Severities:   strings.Split(c.Adapters.Nuclei.Severities, ","),
			TemplateDirs: templateDirs,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"asn_resolve": exec.ASN(asnAd).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"api_extract": exec.APIExtract(extractAd, exec.ExtractQuery(executionConfig(c, "api_extract", 0), policy.DefaultExtract())).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"fuzz": exec.Fuzz(fuzzAd, exec.FuzzQuery(executionConfig(c, "fuzz", 0), policy.FuzzOptions{})).WithRate(rateCtl, rate.ClassQPS),
		"brute": exec.Brute(bruteAd, exec.BruteQuery(executionConfig(c, "brute", 0), policy.BruteforceOptions{})).
			WithRate(rateCtl, rate.ClassQPS),
		"takeover": exec.Takeover(
			takeover.NewQueryDetector(takeover.Config{
				RequestTimeout: 15 * time.Second,
				MaxBodyBytes:   512 << 10,
			}),
			dnsAd,
			exec.TakeoverQuery(executionConfig(c, "takeover", 0), capability.TakeoverQuery{
				RequestTimeout: 15 * time.Second,
			}),
		).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"url_history": exec.URLHistory(
			urlhistory.NewQueryFetcher(urlhistory.Config{}),
			exec.URLHistoryQuery(executionConfig(c, "url_history", 0), capability.URLHistoryQuery{
				IncludeSubdomains: true,
			}),
		).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"sensitive_scan": exec.SensitiveScan(
			// Per-scan engine snapshot: the rule catalog is project-scoped
			// (builtin + global custom + project custom with overrides).
			// One immutable snapshot per job — rule changes take effect on
			// the next job, never mid-job.
			sensitiveProvider,
			pagefetch.NewCapabilityFactory(),
			exec.SensitiveQuery(executionConfig(c, "sensitive_scan", 0), capability.SensitiveQuery{}),
		).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		// page_fetch: the runner-internal page_watch pipeline's single
		// stage. The recorder resolves the watch by project+URL and writes
		// the observation/diff history; the URL asset observation still
		// flows through the normal reduce→merger path. One guarded client
		// + the project auth per job, exactly like sensitive_scan.
		"page_fetch": exec.PageFetch(
			pageWatchRec,
			pagefetch.NewCapabilityFactory(),
			capability.PageWatchFetchQuery{MaxBodyBytes: pagewatch.DefaultMaxBodyBytes},
		).WithRate(rateCtl, rate.ClassQPS),
	}
	if asnAd == nil {
		// No ASN resolver (adapter init failed): drop the capability instead
		// of wiring a nil executor.
		delete(execs, "asn_resolve")
	}
	return execs, closers, vulnConfigured, templateDirs, nil
}

// execCaps extracts the capability names from the executors map as a set for
// the scheduler's WithCapabilities (auto-skip optional stages with no executor).
func execCaps(execs map[string]model.Executor) map[string]struct{} {
	caps := make(map[string]struct{}, len(execs))
	for cap := range execs {
		caps[cap] = struct{}{}
	}
	return caps
}

// resolveNucleiTemplateDirs resolves the nuclei template directories so
// vuln_scan never silently runs with zero templates (the P0 "empty success"
// trap — a bare checkout has no templates, and the old code only logged a
// Warn before proceeding). Returns the merged directory list and whether any
// templates are actually available.
//
// Single config knob: adapters.nuclei.template_dirs. Empty = the default
// convention path <data>/nuclei/ (the unified template-library root;
// the release places full upstream and curated templates directly there).
// nuclei loads recursively, so http/ dns/ dast/ ... subdirs work as-is.
// If the resolved directories hold no
// .yaml/.yml, vulnConfigured=false so /capabilities and MCP can mark the vuln
// capability unavailable instead of letting a vuln scan return an empty set.
func resolveNucleiTemplateDirs(c *config.Config, layout *dirs.Layout, log *slog.Logger) ([]string, bool) {
	var dirs []string
	seen := make(map[string]struct{})
	add := func(d string) {
		d = filepath.Clean(d)
		if d == "" {
			return
		}
		// Resolve symlinks to an absolute real path: nuclei's template
		// loader doesn't follow symlink directories, and a common install
		// symlinks data/nuclei to a checkout elsewhere. Without
		// this the engine loads 0 templates from a valid-looking dir.
		if real, err := filepath.EvalSymlinks(d); err == nil {
			d = real
		} else if abs, err := filepath.Abs(d); err == nil {
			d = abs
		}
		if _, ok := seen[d]; ok {
			return
		}
		seen[d] = struct{}{}
		dirs = append(dirs, d)
	}

	// Explicit config wins; otherwise fall back to <data>/nuclei.
	configured := c.Adapters.Nuclei.TemplateDirs
	if len(configured) == 0 {
		configured = []string{filepath.Join(layout.Data, "nuclei")}
	}
	for _, d := range configured {
		if hasYAMLFiles(d) {
			add(d)
		}
	}

	if len(dirs) == 0 {
		log.Error("nuclei has NO templates — vuln_scan is disabled",
			"hint", "drop a nuclei-templates release into "+filepath.Join(layout.Data, "nuclei")+
				" (nuclei loads subdirs recursively), or set adapters.nuclei.template_dirs to a checkout path")
		return nil, false
	}
	log.Info("nuclei templates resolved", "dirs", dirs)
	return dirs, true
}

// hasYAMLFiles reports whether dir exists and contains at least one .yaml/.yml
// file at any depth (nuclei templates ship in a nested http/ dns/ dast/ ...
// structure, so a shallow check would miss a valid checkout).
func hasYAMLFiles(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	// Resolve symlinks: a common install is to symlink data/nuclei
	// to a checkout elsewhere. filepath.WalkDir does NOT follow symlink
	// directories (Go stdlib behavior), so the walk would see the symlink
	// as a single entry and miss the .yaml files inside. EvalSymlinks
	// resolves to the real path first.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	found := false
	_ = filepath.WalkDir(real, func(_ string, d os.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		name := strings.ToLower(d.Name())
		if strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml") {
			found = true
		}
		return nil
	})
	return found
}

// executionConfig wires engine.capabilities.<name> into executor base queries.
// Adapter-specific whole-scan timeouts retain their documented precedence.
// sensitiveEngineProvider resolves the per-scan detection snapshot: the
// scan's project owns the rule catalog (builtin + global custom + project
// custom rules with overrides applied). One immutable snapshot per job —
// rule changes take effect on the next job, never mid-job.
type sensitiveEngineProvider struct {
	store *storage.Store
	rules *sensrules.RuleService
}

func (p sensitiveEngineProvider) EngineForScan(ctx context.Context, scanID string) (capability.SensitiveEngine, error) {
	sc, err := p.store.GetScan(ctx, scanID)
	if err != nil {
		return nil, fmt.Errorf("resolve scan %s: %w", scanID, err)
	}
	eng, err := p.rules.EngineForProject(ctx, sc.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("sensitive engine for project %s: %w", sc.ProjectID, err)
	}
	return sensitive.AsCapabilityEngine(eng), nil
}

// pageWatchRecorder adapts the pagewatch service to the executor's
// capability.PageWatchRecorder: the executor hands over one fetched page,
// the scan's project is resolved here (the job carries only the scan id),
// and the watch is located by project+URL. A URL nobody watches surfaces as
// capability.ErrPageWatchNone so the executor can still write the plain URL
// observation; every other error propagates and fails the job.
type pageWatchRecorder struct {
	store *storage.Store
	svc   *pagewatch.Service
}

func (p pageWatchRecorder) RecordPageWatchFetch(ctx context.Context, f capability.PageWatchFetch) (capability.PageWatchRecord, error) {
	if strings.TrimSpace(f.ScanID) == "" {
		return capability.PageWatchRecord{}, fmt.Errorf("scan id is required")
	}
	sc, err := p.store.GetScan(ctx, f.ScanID)
	if err != nil {
		return capability.PageWatchRecord{}, fmt.Errorf("resolve scan %s: %w", f.ScanID, err)
	}
	res, err := p.svc.RecordScanFetch(ctx, sc.ProjectID, f.URL, pagewatch.FetchResult{
		StatusCode:  f.StatusCode,
		Body:        f.Body,
		ContentType: f.ContentType,
		FetchedAt:   f.FetchedAt,
		ScanID:      f.ScanID,
	})
	if err != nil {
		if errors.Is(err, pagewatch.ErrWatchNotFound) {
			return capability.PageWatchRecord{}, capability.ErrPageWatchNone
		}
		return capability.PageWatchRecord{}, err
	}
	return capability.PageWatchRecord{
		WatchID:    res.WatchID,
		Changed:    res.Changed,
		ChangeKind: string(res.ChangeKind),
		Similarity: res.Similarity,
		BodyHash:   res.BodyHash,
		Length:     res.Length,
		StatusCode: res.StatusCode,
		Recorded:   res.Recorded,
	}, nil
}

func executionConfig(c *config.Config, name string, adapterTimeout time.Duration) policy.ExecutionPolicy {
	cc := c.Engine.For(name)
	if adapterTimeout > 0 {
		cc.Timeout = adapterTimeout
	}
	return policy.ExecutionPolicy{Concurrency: cc.Concurrency, Timeout: cc.Timeout}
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

// runSchedules fires due schedules (M11). It ticks twice a minute; Fire
// advances next_run_at so a schedule never double-fires within its minute.
// Schedules due while the server was down are caught up on boot.
func runSchedules(ctx context.Context, sched *orchestration.ScheduleService, log *slog.Logger) {
	defer func() {
		if r := recover(); r != nil {
			log.Error("schedule runner panic", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	// Recover schedules that claimed a run but never completed it (crash
	// between ClaimScheduleRun and CompleteScheduleRun) before the regular
	// due-tick loop starts. Without this, a crash in that window permanently
	// lost the fired run (XL-P1 finding).
	if err := sched.Recover(ctx); err != nil {
		log.Warn("schedule recovery failed", "err", err)
	}
	tick := func() {
		now := time.Now()
		due, err := sched.ListDue(ctx, now)
		if err != nil {
			log.Warn("schedule list failed", "err", err)
			return
		}
		for _, sc := range due {
			if err := sched.Fire(ctx, sc); err != nil {
				log.Warn("schedule fire failed", "schedule", sc.ID, "err", err)
			} else {
				log.Info("schedule fired", "schedule", sc.ID, "name", sc.Name)
			}
		}
	}
	tick()
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		}
	}
}

// prunePageWatches enforces page-watch history retention on the same janitor
// cadence as scan events: once at boot, then every 6 hours. The window rides
// the shared events.retention_days knob (0 disables — nothing is pruned).
// Each pass deletes observation history older than the window (each watch
// keeps its newest rows so a quiet watch never loses its baseline) and then
// reclaims content blobs with no remaining reference — watch last_hash, any
// observation, or any asset attrs body_hash (sensitive-scan evidence is
// never pruned while an asset points at it).
func prunePageWatches(ctx context.Context, svc *pagewatch.Service, c *config.Config, log *slog.Logger) {
	days := c.Events.RetentionDays
	if days <= 0 {
		return
	}
	run := func() {
		res, err := svc.RunRetentionOnce(ctx, days, pagewatch.DefaultRetentionKeepPerWatch)
		if err != nil {
			log.Warn("page watch retention failed", "err", err)
			return
		}
		if res.ObservationsDeleted > 0 || res.BlobsDeleted > 0 {
			log.Info("page watch retention pruned",
				"observations", res.ObservationsDeleted, "blobs", res.BlobsDeleted)
		}
	}
	run()
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

// pruneEvents enforces scan_event retention (ADR 0007): once at boot, then
// every 6 hours. retention_days <= 0 keeps events forever. The audit log
// rides the same cadence and knob (批次 5).
func pruneEvents(ctx context.Context, store *storage.Store, c *config.Config, log *slog.Logger) {
	days := c.Events.RetentionDays
	if days <= 0 {
		return
	}
	run := func() {
		before := time.Now().AddDate(0, 0, -days)
		n, err := store.PruneEvents(ctx, before)
		if err != nil {
			log.Warn("event retention failed", "err", err)
			return
		}
		if n > 0 {
			log.Info("scan events pruned", "older_than", before.UTC().Format(time.RFC3339), "count", n)
		}
		if na, err := store.PruneAudit(ctx, before); err != nil {
			log.Warn("audit retention failed", "err", err)
		} else if na > 0 {
			log.Info("audit entries pruned", "older_than", before.UTC().Format(time.RFC3339), "count", na)
		}
	}
	run()
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}
