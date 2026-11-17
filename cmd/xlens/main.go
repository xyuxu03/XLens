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

	"github.com/xyuxu/xlens/internal/adapter/alterx"
	"github.com/xyuxu/xlens/internal/adapter/apiextract"
	"github.com/xyuxu/xlens/internal/adapter/asn"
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
	"github.com/xyuxu/xlens/internal/adapter/subfinder"
	"github.com/xyuxu/xlens/internal/adapter/tlsx"
	xlai "github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/ai/einoadk"
	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/config"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/dirs"
	"github.com/xyuxu/xlens/internal/discovery"
	"github.com/xyuxu/xlens/internal/enrich/cve"
	"github.com/xyuxu/xlens/internal/enrich/github"
	"github.com/xyuxu/xlens/internal/enrich/icp"
	"github.com/xyuxu/xlens/internal/enrich/monitor"
	"github.com/xyuxu/xlens/internal/logging"
	xlmcp "github.com/xyuxu/xlens/internal/mcp"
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
	"github.com/xyuxu/xlens/internal/service/notify"
	"github.com/xyuxu/xlens/internal/service/orchestration"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
	"github.com/xyuxu/xlens/internal/storage"
	"github.com/xyuxu/xlens/internal/version"
	"github.com/xyuxu/xlens/internal/webui"
)

func main() {
	// Web-only product (P4): a bare invocation serves the web console —
	// no subcommand dance. Explicit subcommands stay for the auxiliary
	// modes (mcp stdio, user management, migration).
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
	case os.Args[1] == "migrate":
		runMigrate(os.Args[2:])
	case os.Args[1] == "backup":
		runBackup(os.Args[2:])
	case os.Args[1] == "restore":
		runRestore(os.Args[2:])
	case os.Args[1] == "user":
		runUser(os.Args[2:])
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
	fmt.Fprintln(os.Stderr, "  migrate  apply database migrations and exit")
	fmt.Fprintln(os.Stderr, "  backup   online SQLite backup: --output FILE")
	fmt.Fprintln(os.Stderr, "  restore  offline staged restore: --input FILE (server must be stopped)")
	fmt.Fprintln(os.Stderr, "  user     account management: add|list|passwd|role|disable")
	fmt.Fprintln(os.Stderr, "  version  print the version")
	fmt.Fprintln(os.Stderr, "web flags: --port N (listen port)  --host H (bind host, e.g. 0.0.0.0)")
	fmt.Fprintln(os.Stderr, "           --data-dir DIR (writable data root; config at DIR/config/xlens.yaml)")
	fmt.Fprintln(os.Stderr, "           --config FILE (explicit config file)")
}

// boot assembles the runtime environment: resolve the directory layout
// (explicit root > portable marker > executable-side default > platform
// fallback), locate or generate the config, and start dual-writer (stderr +
// rotating file) logging. args is the flag slice of the running mode (may be
// nil for the bare web run).
func registerBootFlags(fs *flag.FlagSet) (configPath, dataDir *string) {
	configPath = fs.String("config", "", "config file (default: <config dir>/xlens.yaml, then ./xlens.yaml)")
	dataDir = fs.String("data-dir", "", "root for config/data/logs/cache (overrides portable/platform layout)")
	return configPath, dataDir
}

func boot(fs *flag.FlagSet, args []string) (*config.Config, *dirs.Layout, *slog.Logger, func()) {
	cfgFlag, dataDirFlag := registerBootFlags(fs)
	return bootWithFlags(fs, args, cfgFlag, dataDirFlag)
}

func bootWithFlags(fs *flag.FlagSet, args []string, cfgFlag, dataDirFlag *string) (*config.Config, *dirs.Layout, *slog.Logger, func()) {
	_ = fs.Parse(args)

	explicit := *dataDirFlag
	if explicit == "" {
		explicit = os.Getenv("XLEN_DATA_DIR")
	}
	layout, err := dirs.Resolve(explicit)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dirs error:", err)
		fmt.Fprintln(os.Stderr, "hint: no root needed — point the data root at a writable directory,")
		fmt.Fprintln(os.Stderr, "      e.g.  xlens --data-dir /www/xlens   (or XLEN_DATA_DIR=/www/xlens)")
		os.Exit(1)
	}

	// Locate the config: --config > layout config dir > ./xlens.yaml (cwd).
	cfgPath := ""
	switch {
	case *cfgFlag != "":
		cfgPath = *cfgFlag
	case fileExists(layout.ConfigPath()):
		cfgPath = layout.ConfigPath()
	case fileExists("xlens.yaml"):
		cfgPath = "xlens.yaml"
	}

	var c *config.Config
	if cfgPath != "" {
		loaded, err := config.Load(cfgPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "config error:", err)
			os.Exit(1)
		}
		c = loaded
	} else {
		// First run with no config anywhere: release the yaml into the
		// resolved layout's config dir (the executable-side self-contained
		// ./config by default) when that directory is writable. Otherwise
		// fall back to the resolved layout, whose failure carries the
		// writable-root hint.
		target := layout.ConfigPath()
		cfgPath = target
		// Console output only — the token must not land in the log file.
		if token, err := config.WriteDefault(target); err == nil {
			fmt.Printf("xlens: 首次启动，已生成配置 %s\nxlens: master token: %s\n", target, token)
			loaded, lerr := config.Load(target)
			if lerr != nil {
				fmt.Fprintln(os.Stderr, "config error:", lerr)
				os.Exit(1)
			}
			c = loaded
		} else if fileExists(target) {
			// Another first boot won the O_EXCL creation race. Always load the
			// winning file; never run with a different in-memory token.
			loaded, lerr := config.Load(target)
			if lerr != nil {
				fmt.Fprintln(os.Stderr, "config error:", lerr)
				os.Exit(1)
			}
			c = loaded
		} else {
			fmt.Fprintf(os.Stderr, "xlens: 配置生成失败（%v），使用内置默认值（本次运行无 yaml 文件）\n", err)
			fmt.Fprintf(os.Stderr, "hint: 数据根目录不可写 —— 用可写目录重跑： xlens --data-dir /www/xlens/data\n")
			loaded, lerr := config.Load("")
			if lerr != nil {
				fmt.Fprintln(os.Stderr, "config error:", lerr)
				os.Exit(1)
			}
			c = loaded
		}
	}

	// config data_dir acts as an explicit root when no flag/env override was
	// given (the executable-side default is a fallback, not a user choice, so
	// an explicit data_dir in the yaml still wins over it).
	if explicit == "" && c.DataDir != "" {
		if re, err := dirs.Resolve(c.DataDir); err == nil {
			layout = re
		}
	}
	if err := layout.Ensure(); err != nil {
		fmt.Fprintln(os.Stderr, "dirs error:", err)
		fmt.Fprintln(os.Stderr, "hint: no root needed — point the data root at a writable directory,")
		fmt.Fprintln(os.Stderr, "      e.g.  xlens --data-dir /www/xlens   (or XLEN_DATA_DIR=/www/xlens)")
		os.Exit(1)
	}

	log, closeLog := setupLog(c, layout)
	warnPrivatePermissions(log, cfgPath, filepath.Join(layout.Logs, "xlens.log"))
	return c, layout, log, closeLog
}

func fileExists(path string) bool {
	st, err := os.Stat(path) //nolint:gosec // config lookup, not user-supplied content
	return err == nil && !st.IsDir()
}

// dbPath resolves the SQLite database location: config database.path or the
// layout data directory (ADR 0007).
func dbPath(c *config.Config, layout *dirs.Layout) string {
	if c.Database.Path != "" {
		return c.Database.Path
	}
	return filepath.Join(layout.Data, "xlens.db")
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

func runMigrate(args []string) {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	c, layout, log, closeLog := boot(fs, args)
	defer closeLog()
	ctx := context.Background()
	if err := storage.Migrate(ctx, dbPath(c, layout)); err != nil {
		log.Error("migration failed", "err", err)
		os.Exit(1)
	}
	log.Info("migrations applied")
}

func runBackup(args []string) {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	output := fs.String("output", "", "new backup file (default: <data>/backups/xlens-TIMESTAMP.db)")
	c, layout, log, closeLog := boot(fs, args)
	defer closeLog()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	source := dbPath(c, layout)
	db, err := storage.Connect(ctx, source)
	if err != nil {
		log.Error("connect database", "err", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()
	destination := *output
	if destination == "" {
		destination = filepath.Join(layout.Data, "backups", "xlens-"+time.Now().UTC().Format("20060102-150405")+".db")
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		log.Error("resolve backup path", "err", err)
		os.Exit(1)
	}
	if sourceFile, ok := storage.DatabaseFilePath(source); ok {
		if sourceAbs, absErr := filepath.Abs(sourceFile); absErr == nil && sourceAbs == destination {
			log.Error("backup output must differ from the live database")
			os.Exit(1)
		}
	}
	if err := storage.Backup(ctx, db, destination); err != nil {
		log.Error("backup failed", "err", err)
		os.Exit(1)
	}
	log.Info("backup verified", "output", destination)
}

func runRestore(args []string) {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	input := fs.String("input", "", "verified backup file to restore")
	c, layout, log, closeLog := boot(fs, args)
	defer closeLog()
	if *input == "" {
		log.Error("restore requires --input FILE")
		os.Exit(2)
	}
	lock, err := dirs.AcquireInstanceLock(layout.Data)
	if err != nil {
		log.Error("restore requires the XLens server to be stopped", "err", err)
		os.Exit(1)
	}
	defer func() { _ = lock.Close() }()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	target, ok := storage.DatabaseFilePath(dbPath(c, layout))
	if !ok {
		log.Error("restore requires a local file-backed database")
		os.Exit(1)
	}
	rollback, err := storage.RestoreOffline(ctx, target, *input)
	if err != nil {
		log.Error("restore failed", "err", err)
		os.Exit(1)
	}
	log.Info("restore verified", "database", target, "previous_database", rollback)
}

// runUser manages console accounts (xlens user add|list|passwd|role|disable).
// Agents keep authenticating with the static config token; accounts serve the
// web console login.
func runUser(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: xlens user <add|list|passwd|role|disable> [flags]")
		os.Exit(2)
	}
	sub := args[0]
	fs := flag.NewFlagSet("user "+sub, flag.ExitOnError)
	username := fs.String("u", "", "username")
	password := fs.String("p", "", "password")
	role := fs.String("r", "", "role (system_admin|admin|viewer)")
	cfgFlag, dataDirFlag := registerBootFlags(fs)
	if err := fs.Parse(args[1:]); err != nil {
		os.Exit(2)
	}
	c, layout, log, closeLog := bootWithFlags(fs, nil, cfgFlag, dataDirFlag)
	defer closeLog()
	ctx := context.Background()

	if err := storage.Migrate(ctx, dbPath(c, layout)); err != nil {
		log.Error("migration failed", "err", err)
		os.Exit(1)
	}
	db, err := storage.Connect(ctx, dbPath(c, layout))
	if err != nil {
		log.Error("connect database", "err", err)
		os.Exit(1)
	}
	defer func() { _ = db.Close() }()
	authSvc := auth.NewService(storage.NewStore(db), nil, log)

	switch sub {
	case "add":
		if *role == "" {
			*role = "viewer"
		}
		u, err := authSvc.CreateUser(ctx, *username, *password, user.Role(*role))
		if err != nil {
			log.Error("user add failed", "err", err)
			os.Exit(1)
		}
		fmt.Printf("created user %s (role=%s id=%s)\n", u.Username, u.Role, u.ID)
	case "list":
		users, err := authSvc.List(ctx)
		if err != nil {
			log.Error("user list failed", "err", err)
			os.Exit(1)
		}
		if len(users) == 0 {
			fmt.Println("no accounts configured")
			return
		}
		fmt.Printf("%-24s %-8s %-8s %-11s %s\n", "USERNAME", "ROLE", "DISABLED", "LAST_LOGIN", "ID")
		for _, u := range users {
			last := "-"
			if u.LastLoginAt != nil {
				last = u.LastLoginAt.Local().Format(time.RFC3339)
			}
			fmt.Printf("%-24s %-8s %-8t %-11s %s\n", u.Username, u.Role, u.Disabled, last, u.ID)
		}
	case "passwd":
		u, err := authSvc.GetByName(ctx, *username)
		if err == nil {
			err = authSvc.SetPassword(ctx, u.ID, *password)
		}
		if err != nil {
			log.Error("user passwd failed", "err", err)
			os.Exit(1)
		}
		fmt.Println("password updated")
	case "role":
		u, err := authSvc.GetByName(ctx, *username)
		if err == nil {
			err = authSvc.SetRole(ctx, u.ID, user.Role(*role))
		}
		if err != nil {
			log.Error("user role failed", "err", err)
			os.Exit(1)
		}
		fmt.Println("role updated")
	case "disable":
		u, err := authSvc.GetByName(ctx, *username)
		if err == nil {
			err = authSvc.SetDisabled(ctx, u.ID, true)
		}
		if err != nil {
			log.Error("user disable failed", "err", err)
			os.Exit(1)
		}
		fmt.Println("user disabled")
	default:
		fmt.Fprintln(os.Stderr, "usage: xlens user <add|list|passwd|role|disable> [flags]")
		os.Exit(2)
	}
}

// runtime is the fully assembled in-process Scanner Platform (MVP: control
// plane + worker plane in one binary, architecture §2). Shared by serve
// (REST/SSE + streamable-HTTP MCP) and the stdio MCP subcommand.
type runtime struct {
	store       *storage.Store
	svc         *service.Services
	ai          *xlai.Service
	authSvc     *auth.Service
	mcpTokens   *auth.MCPTokenService
	mcpPolicy   *xlmcp.Policy
	sch         *scheduler.Scheduler
	wpool       *worker.Pool
	execs       map[string]model.Executor
	rateCtl     *rate.Controller
	background  *orchestration.Background
	schedulerUp *atomic.Bool
	closeFns    []func()
}

// icpTaskRecovery is the lifecycle seam implemented by the ICP task service.
// Recover must resume/requeue persisted work using the supplied runtime root.
type icpTaskRecovery interface {
	Recover(context.Context) error
}

type icpTaskShutdown interface {
	Shutdown(context.Context) error
}

// buildRuntime wires storage, rate, planner, queue, executors (real PD
// adapters behind typed executors), emit factory, scheduler and worker pool,
// then starts the background loops.
func buildRuntime(ctx context.Context, c *config.Config, layout *dirs.Layout, log *slog.Logger) (*runtime, error) {
	instanceLock, err := dirs.AcquireInstanceLock(layout.Data)
	if err != nil {
		return nil, err
	}
	databasePath := dbPath(c, layout)
	privatePaths := []string{filepath.Join(layout.Data, "auth-secret")}
	if filename, ok := storage.DatabaseFilePath(databasePath); ok {
		privatePaths = append(privatePaths, filename, filename+"-wal", filename+"-shm")
	}
	warnPrivatePermissions(log, privatePaths...)
	db, err := storage.Connect(ctx, databasePath)
	if err != nil {
		_ = instanceLock.Close()
		return nil, fmt.Errorf("connect database: %w", err)
	}
	if err := storage.Migrate(ctx, dbPath(c, layout)); err != nil {
		_ = db.Close()
		_ = instanceLock.Close()
		return nil, fmt.Errorf("migrate: %w", err)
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
	execs, closers, vulnConfigured, vulnTemplateDirs, err2 := buildExecutors(c, layout, store, rateCtl, asnAd, log)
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
			log.Warn("no accounts configured", "hint", "xlens user add -u <name> -p <password> -r admin")
		}
	}

	wpool := worker.New(q, execs, emit, worker.Config{
		Owner:    "xlens",
		Slots:    workerSlots(c, execs),
		LeaseTTL: 60 * time.Second,
	}, log).WithCancels(reg)

	svc := service.New(store, store, store, pl, sch, asnResolver, log)
	svc.Scans.WithBackground(background)
	if svc.RuntimeConfig != nil {
		svc.RuntimeConfig.WithDefaultPreset(c.Policy.DefaultPreset)
	}
	aiStore := storage.NewAIRepo(db)
	aiSvc := xlai.NewService(aiStore, store, svc.Queries, einoadk.NewOpenAI).
		WithBackground(background).
		WithAssist(service.NewAIReconRunner(svc.Scans), einoadk.NewAssistAgent, aiStore).
		WithJSEndpointSink(storage.NewEndpointRepo(db)).
		WithChatExecutor(service.NewAIChatExecutor(svc.Queries, svc.Scans, svc.Projects, svc.ICPLookup, svc.Schedules))
	if err := aiSvc.RecoverAssist(ctx); err != nil {
		log.Warn("recover AI assist actions", "err", err)
	}
	// XLens targets a zero-paid-dependency deployment: the built-in
	// credential-free passive sources are the intended default, so a missing
	// provider-config is normal and must not warn. The flag stays exposed via
	// /capabilities and MCP list_capabilities for agents that care.
	svc.SubfinderConfigured = subfinder.ProvidersConfigured(c.Adapters.Subfinder.ProviderConfig)
	svc.VulnConfigured = vulnConfigured
	svc.VulnTemplateDirs = vulnTemplateDirs
	svc.VulnTemplateRoot = filepath.Join(layout.Data, "nuclei-templates")
	svc.System = platform.NewSystemService(db, databasePath, layout.Data, version.Version).WithVulnConfigured(vulnConfigured)
	svc.Fingerprints = rules.NewFingerprintService(store)
	reduce.SetTechnologyMatcher(svc.Fingerprints.Match)
	// Prime fresh deployments with starter wordlists, Nuclei templates and
	// fingerprints; custom namespaces are preserved.
	if counts, seedErr := rules.SeedBuiltinRuleAssets(backgroundCtx, layout.Data, svc.VulnTemplateRoot, svc.CDNs, svc.Fingerprints); seedErr != nil {
		log.Warn("seed builtin rule assets", "counts", counts, "err", seedErr)
	} else if total := counts["dictionaries"] + counts["nuclei"] + counts["fingerprints"] + counts["cdn"]; total > 0 {
		log.Info("synced builtin rule assets", "counts", counts)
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
			// AI JS analysis is manual-only (POST /api/v1/ai/js/analyze): a
			// completed scan must never create an unbounded token bill.
		})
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
				if recovery, ok := any(svc.ICP).(icpTaskRecovery); ok {
					if err := recovery.Recover(backgroundCtx); err != nil {
						log.Warn("recover ICP tasks", "err", err)
					}
				}
			}
		}
	}
	ghToken := c.Enrich.GitHub.Token
	if ghToken == "" {
		ghToken = os.Getenv("GITHUB_TOKEN")
	}
	cveKey := c.Enrich.CVE.APIKey
	if cveKey == "" {
		cveKey = os.Getenv("NVD_API_KEY")
	}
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
		store:       store,
		svc:         svc,
		ai:          aiSvc,
		authSvc:     authSvc,
		mcpTokens:   mcpTokens,
		mcpPolicy:   mcpPolicy,
		sch:         sch,
		wpool:       wpool,
		execs:       execs,
		rateCtl:     rateCtl,
		background:  background,
		schedulerUp: schedulerUp,
		closeFns: append([]func(){func() { _ = db.Close() }}, append(closers, func() {
			if err := instanceLock.Close(); err != nil {
				log.Warn("release data directory lock", "err", err)
			}
		})...),
	}, nil
}

func (rt *runtime) close(log *slog.Logger) error {
	if err := rt.background.Shutdown(15 * time.Second); err != nil {
		// Keep the DB open when work is still live: closing it here would only
		// replace a visible drain failure with misleading sql.ErrClosed errors.
		return err
	}
	if rt.svc != nil && rt.svc.ICP != nil {
		if lifecycle, ok := any(rt.svc.ICP).(icpTaskShutdown); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			err := lifecycle.Shutdown(ctx)
			cancel()
			if err != nil {
				return fmt.Errorf("ICP shutdown: %w", err)
			}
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
	// Spring-Boot-style boot overrides, parsed together with --config /
	// --data-dir (registered before boot parses the shared slice).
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
	// Production binary: gin stays quiet (release mode) unless explicitly
	// asked to be verbose (GIN_MODE=debug or log.level=debug silences nothing).
	if os.Getenv("GIN_MODE") == "" && !strings.EqualFold(c.Log.Level, "debug") {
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
	if !loopbackListen(c.Listen) && strings.TrimSpace(c.Token) == "" && rt.authSvc == nil {
		return fmt.Errorf("refusing non-loopback listen without a static token or available account authentication")
	}

	router := gin.New()
	router.Use(gin.Recovery(), limitRequestBodies(maxHTTPRequestBodyBytes), api.SecurityHeaders(), api.HTTPBasicAuth(c.HTTPAuth))
	api.New(rt.svc, rt.authSvc, c.Token).WithBackground(rt.background).WithAI(rt.ai).WithMCPTokens(rt.mcpTokens).WithMCPPolicy(rt.mcpPolicy).Mount(router)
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
	// /mcp/core is the six-tool AI-first surface; /mcp retains all power-user
	// tools for existing integrations.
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
			p := auth.MCPPrincipal(gc.GetHeader("Authorization"), c.Token, rt.authSvc, rt.mcpTokens)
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
	if c.HTTPAuth.Enabled {
		log.Info("HTTP Basic Auth enabled for console and REST API; use HTTPS on public networks")
	}
	listener, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", c.Listen, err)
	}
	serveErrors := make(chan error, 1)
	go func() {
		log.Info("xlens listening", "addr", c.Listen, "version", version.Version,
			"capabilities", len(rt.execs), "workers", rt.wpool.Capabilities())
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

	log.Info("xlens mcp (stdio) ready", "capabilities", len(rt.execs))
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

// buildExecutors wires the PD adapters behind typed executors with base
// queries derived from the platform config. PD parameters never cross this
// boundary (architecture §12). asnAd is shared with the service layer (AS
// pre-resolution for scan_asn).
func buildExecutors(c *config.Config, layout *dirs.Layout, outputs exec.OutputStore, rateCtl *rate.Controller, asnAd *asn.Adapter, log *slog.Logger) (map[string]model.Executor, []func(), bool, []string, error) {
	var closers []func()

	subAd := subfinder.New(subfinder.Config{
		ProviderConfig: c.Adapters.Subfinder.ProviderConfig,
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
	templateDirs, vulnConfigured := resolveNucleiTemplateDirs(c, layout, log)
	vulnAd := nuclei.New(nuclei.Config{
		TemplateDirs:         templateDirs,
		Severities:           c.Adapters.Nuclei.Severities,
		Tags:                 c.Adapters.Nuclei.Tags,
		TemplateThreads:      c.Adapters.Nuclei.TemplateThreads,
		HostThreads:          c.Adapters.Nuclei.HostThreads,
		Timeout:              c.Adapters.Nuclei.Timeout,
		RestrictLocalNetwork: c.Adapters.Nuclei.RestrictLocalNetwork,
		DefaultTemplateRoot:  filepath.Join(layout.Data, "nuclei-templates"),
	}, log)
	closers = append(closers, vulnAd.Close)
	genBase := alterx.New(log)
	// Active subdomain bruteforce wordlist: config file path or the embedded
	// curated set (P2, ADR 0009 brute stage).
	bruteWords, err := discovery.LoadBruteWords(c.Adapters.Brute.Wordlist)
	if err != nil {
		log.Warn("brute wordlist load failed, using embedded default", "err", err)
		bruteWords = discovery.DefaultBruteWords()
	}
	defaultBruteWords := strings.Join(bruteWords, ",")
	genAd := dictionary.NewGenerator(genBase, filepath.Join(layout.Data, "dictionaries", "subdomain-brute.txt"), defaultBruteWords)
	extractAd := apiextract.New(apiextract.Config{}, log)
	// In-process directory/content fuzzer (no external binary, no operator
	// knobs): fixed bounded profile, optional custom wordlist only.
	fuzzBase := httpfuzz.New(httpfuzz.Config{
		Wordlist: c.Adapters.Fuzz.Wordlist,
	}, log)
	fuzzAd := dictionary.NewFuzzer(fuzzBase, filepath.Join(layout.Data, "dictionaries", "file-fuzz.txt"), c.Adapters.Fuzz.Wordlist)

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
		"generate": exec.Generate(genAd, exec.GeneratorQuery(executionConfig(c, "generate", 0), policy.BruteforceOptions{
			Wordlist: defaultBruteWords,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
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
		"service_fingerprint": exec.Fingerprint(fpAd, exec.FingerprintQuery(executionConfig(c, "service_fingerprint", 0))).WithRate(rateCtl, rate.ClassQPS),
		"crawl": exec.Crawl(crawlAd, exec.CrawlQuery(executionConfig(c, "crawl", c.Adapters.Katana.Timeout), policy.CrawlOptions{
			Depth:          c.Adapters.Katana.Depth,
			RateLimit:      c.Adapters.Katana.RateLimit,
			KnownFiles:     c.Adapters.Katana.KnownFiles,
			FormExtraction: c.Adapters.Katana.FormExtraction,
			JSExtract:      c.Adapters.Katana.ScrapeJSResponses,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"vuln_scan": exec.VulnScan(vulnAd, exec.VulnScanQuery(executionConfig(c, "vuln_scan", c.Adapters.Nuclei.Timeout), policy.VulnOptions{
			Tags:         c.Adapters.Nuclei.Tags,
			Severities:   strings.Split(c.Adapters.Nuclei.Severities, ","),
			TemplateDirs: templateDirs,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"asn_resolve": exec.ASN(asnAd).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"api_extract": exec.APIExtract(extractAd, exec.ExtractQuery(executionConfig(c, "api_extract", 0), policy.DefaultExtract())).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"fuzz": exec.Fuzz(fuzzAd, exec.FuzzQuery(executionConfig(c, "fuzz", 0), policy.FuzzOptions{
			Wordlist: c.Adapters.Fuzz.Wordlist,
		})).WithRate(rateCtl, rate.ClassQPS),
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
// convention path <data>/nuclei-templates/. nuclei loads recursively, so a
// full nuclei-templates release (http/ dns/ dast/ ... subdirs) dropped into
// that path works with no config edit. If the resolved directories hold no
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
		// symlinks data/nuclei-templates to a checkout elsewhere. Without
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

	// Explicit config wins; otherwise fall back to <data>/nuclei-templates.
	configured := c.Adapters.Nuclei.TemplateDirs
	if len(configured) == 0 {
		configured = []string{filepath.Join(layout.Data, "nuclei-templates")}
	}
	for _, d := range configured {
		if hasYAMLFiles(d) {
			add(d)
		}
	}

	if len(dirs) == 0 {
		log.Error("nuclei has NO templates — vuln_scan is disabled",
			"hint", "drop a nuclei-templates release into "+filepath.Join(layout.Data, "nuclei-templates")+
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
	// Resolve symlinks: a common install is to symlink data/nuclei-templates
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
