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
		runServe(nil)
		return
	case os.Args[1] == "web":
		runServe(os.Args[2:])
	case os.Args[1] == "mcp":
		runMCP(os.Args[2:])
	case os.Args[1] == "migrate":
		runMigrate(os.Args[2:])
	case os.Args[1] == "user":
		runUser(os.Args[2:])
	case os.Args[1] == "version":
		fmt.Println("xlens", version.Version)
	case strings.HasPrefix(os.Args[1], "-"):
		// Flags without a subcommand: web mode (e.g. xlens --data-dir /x).
		runServe(os.Args[1:])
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
func boot(fs *flag.FlagSet, args []string) (*config.Config, *dirs.Layout, *slog.Logger, func()) {
	cfgFlag := fs.String("config", "", "config file (default: <config dir>/xlens.yaml, then ./xlens.yaml)")
	dataDirFlag := fs.String("data-dir", "", "root for config/data/logs/cache (overrides portable/platform layout)")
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
		// Console output only — the token must not land in the log file.
		if token, err := config.WriteDefault(target); err == nil {
			fmt.Printf("xlens: 首次启动，已生成配置 %s\nxlens: master token: %s\n", target, token)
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
			closeFn = func() { _ = rot.Close() }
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
	if err := fs.Parse(args[1:]); err != nil {
		os.Exit(2)
	}
	c, layout, log, closeLog := boot(fs, args)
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
	store     *storage.Store
	svc       *service.Services
	ai        *xlai.Service
	authSvc   *auth.Service
	mcpTokens *auth.MCPTokenService
	mcpPolicy *xlmcp.Policy
	sch       *scheduler.Scheduler
	wpool     *worker.Pool
	execs     map[string]model.Executor
	rateCtl   *rate.Controller
	workers   chan struct{} // closed when the worker pool drains
	closeFns  []func()
}

// buildRuntime wires storage, rate, planner, queue, executors (real PD
// adapters behind typed executors), emit factory, scheduler and worker pool,
// then starts the background loops.
func buildRuntime(ctx context.Context, c *config.Config, layout *dirs.Layout, log *slog.Logger) (*runtime, error) {
	databasePath := dbPath(c, layout)
	db, err := storage.Connect(ctx, databasePath)
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	if err := storage.Migrate(ctx, dbPath(c, layout)); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	store := storage.NewStore(db)

	rateCtl := rate.New(rateConfig(c))
	go sweepRateBuckets(ctx, rateCtl, log)
	go pruneEvents(ctx, store, c, log)

	pl := planner.New(mapcidr.New())
	q := queue.New(store,
		queue.WithLeaseTTL(60*time.Second),
		queue.WithMaxAttempts(c.Engine.DefaultMaxAttempts),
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
		rateCtl.Close()
		_ = db.Close()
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
	aiStore := storage.NewAIRepo(db)
	aiSvc := xlai.NewService(aiStore, store, svc.Queries, einoadk.NewOpenAI).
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
	if counts, seedErr := rules.SeedBuiltinRuleAssets(context.Background(), layout.Data, svc.VulnTemplateRoot, svc.CDNs, svc.Fingerprints); seedErr != nil {
		log.Warn("seed builtin rule assets", "counts", counts, "err", seedErr)
	} else if total := counts["dictionaries"] + counts["nuclei"] + counts["fingerprints"] + counts["cdn"]; total > 0 {
		log.Info("synced builtin rule assets", "counts", counts)
	}
	if svc.CDNs != nil {
		reduce.SetCDNMatcher(svc.CDNs.Match)
	}
	svc.Screenshots = scan.NewScreenshotService(store, store, store, svc.Scans, httpx.New(httpx.Config{}, log), layout.Data)
	sch.WithOnScanComplete(func(ctx context.Context, scanID string) {
		shotCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		n, err := svc.Screenshots.CaptureScan(shotCtx, scanID, 12)
		if err != nil {
			log.Warn("scan screenshots failed", "scan", scanID, "err", err)
		} else if n > 0 {
			log.Info("scan screenshots captured", "scan", scanID, "count", n)
		}
		// AI JS analysis is manual-only (POST /api/v1/ai/js/analyze): a
		// completed scan must never create an unbounded token bill. Operators
		// trigger it explicitly; results land in ai_endpoint_candidate.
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
		go svc.IntelMonitors.Run(ctx)
	}
	if ns, ok := any(store).(model.NotifyStore); ok {
		svc.Notifications = notify.NewNotificationService(ns, store, svc.Scans, c.Notify.ConsoleURL, log).WithAudit(svc.Audit)
		go svc.Notifications.Run(ctx)
		if svc.IntelMonitors != nil {
			svc.IntelMonitors.WithNotify(svc.Notifications.NotifyIntel)
		}
	}
	if svc.Schedules != nil {
		go runSchedules(ctx, svc.Schedules, log)
	}

	mcpTokens := auth.NewMCPTokenService(store)
	mcpPolicy := xlmcp.NewPolicy(svc)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Error("scheduler panic", "panic", r, "stack", string(debug.Stack()))
			}
		}()
		if err := sch.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Error("scheduler stopped", "err", err)
		}
	}()
	// The lease reaper reclaims jobs whose worker died (crash, SIGKILL,
	// hung executor): without it a restart leaves zombie leases that starve
	// their stage forever.
	go q.RunReaper(ctx, queue.DefaultReapInterval, log)
	workers := make(chan struct{})
	go func() {
		defer close(workers)
		defer func() {
			if r := recover(); r != nil {
				log.Error("worker pool panic", "panic", r, "stack", string(debug.Stack()))
			}
		}()
		_ = wpool.Run(ctx)
	}()

	return &runtime{
		store:     store,
		svc:       svc,
		ai:        aiSvc,
		authSvc:   authSvc,
		mcpTokens: mcpTokens,
		mcpPolicy: mcpPolicy,
		sch:       sch,
		wpool:     wpool,
		execs:     execs,
		rateCtl:   rateCtl,
		workers:   workers,
		closeFns:  append([]func(){func() { _ = db.Close() }}, closers...),
	}, nil
}

func (rt *runtime) close(log *slog.Logger) {
	rt.rateCtl.Close()
	for _, fn := range rt.closeFns {
		fn()
	}
	_ = log
}

// runServe assembles the runtime and serves REST/SSE + streamable-HTTP MCP
// on one port with one Bearer token (M4 + M5).
func runServe(args []string) {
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
			fmt.Fprintln(os.Stderr, "invalid --port (1-65535):", *portFlag)
			os.Exit(2)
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
		log.Error("startup", "err", err)
		os.Exit(1)
	}
	defer rt.close(log)

	router := gin.New()
	router.Use(gin.Recovery(), api.SecurityHeaders(), api.HTTPBasicAuth(c.HTTPAuth))
	api.New(rt.svc, rt.authSvc, c.Token).WithAI(rt.ai).WithMCPTokens(rt.mcpTokens).WithMCPPolicy(rt.mcpPolicy).Mount(router)
	// Embedded Vue console (same-origin; `make release` bakes the real build).
	if webui.Placeholder() {
		log.Info("web console not embedded in this build", "hint", "make release")
	}
	webui.Mount(router)
	health := func(gc *gin.Context) {
		gc.JSON(http.StatusOK, gin.H{"status": "ok", "version": version.Version})
	}
	router.GET("/health", health)
	router.GET("/api/v1/health", health)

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
	}
	if c.HTTPAuth.Enabled {
		log.Info("HTTP Basic Auth enabled for console and REST API; use HTTPS on public networks")
	}
	go func() {
		log.Info("xlens listening", "addr", c.Listen, "version", version.Version,
			"capabilities", len(rt.execs), "workers", rt.wpool.Capabilities())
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
	case <-rt.workers:
	case <-time.After(15 * time.Second):
		log.Warn("workers did not drain in time")
	}
	log.Info("stopped")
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
	defer rt.close(log)

	log.Info("xlens mcp (stdio) ready", "capabilities", len(rt.execs))
	if err := xlmcp.ServeStdioWithPolicy(ctx, rt.svc, version.Version, rt.mcpPolicy); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("mcp stdio", "err", err)
		os.Exit(1)
	}
	log.Info("stopped")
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
	defaultExec := policy.ExecutionPolicy{Timeout: c.Engine.DefaultTimeout}
	// Resolve the port coverage once at boot: explicit ports/topPorts win,
	// else the port_preset (common/top-1000/full/custom) picks the default.
	// Before this resolution naabu fell back to its hardcoded 80,443, leaving
	// the network/full discovery strategies blind to real attack surface.
	resolvedPorts, resolvedTopPorts := policy.ResolvePortPreset(
		c.Adapters.Naabu.PortPreset, c.Adapters.Naabu.Ports, c.Adapters.Naabu.TopPorts)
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
		"generate": exec.Generate(genAd, exec.GeneratorQuery(defaultExec, policy.BruteforceOptions{
			Wordlist: defaultBruteWords,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"port_scan": exec.Port(portAd, exec.PortQuery(policy.ExecutionPolicy{
			PPS:     c.Adapters.Naabu.Rate,
			Timeout: c.Adapters.Naabu.Timeout,
		}, policy.PortOptions{
			Mode:     c.Adapters.Naabu.ScanMode,
			Ports:    resolvedPorts,
			TopPorts: resolvedTopPorts,
		})).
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
		"service_fingerprint": exec.Fingerprint(fpAd, exec.FingerprintQuery(policy.ExecutionPolicy{
			Concurrency: c.Engine.For("service_fingerprint").Concurrency,
			Timeout:     c.Engine.DefaultTimeout,
		})).WithRate(rateCtl, rate.ClassQPS),
		"crawl": exec.Crawl(crawlAd, exec.CrawlQuery(policy.ExecutionPolicy{
			Timeout: c.Adapters.Katana.Timeout,
		}, policy.CrawlOptions{
			Depth:          c.Adapters.Katana.Depth,
			RateLimit:      c.Adapters.Katana.RateLimit,
			KnownFiles:     c.Adapters.Katana.KnownFiles,
			FormExtraction: c.Adapters.Katana.FormExtraction,
			JSExtract:      c.Adapters.Katana.ScrapeJSResponses,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"vuln_scan": exec.VulnScan(vulnAd, exec.VulnScanQuery(policy.ExecutionPolicy{
			Timeout: c.Adapters.Nuclei.Timeout,
		}, policy.VulnOptions{
			Tags:         c.Adapters.Nuclei.Tags,
			Severities:   strings.Split(c.Adapters.Nuclei.Severities, ","),
			TemplateDirs: templateDirs,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"asn_resolve": exec.ASN(asnAd).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"api_extract": exec.APIExtract(extractAd, exec.ExtractQuery(defaultExec, policy.DefaultExtract())).
			WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"fuzz": exec.Fuzz(fuzzAd, exec.FuzzQuery(policy.ExecutionPolicy{
			Timeout: c.Engine.DefaultTimeout,
		}, policy.FuzzOptions{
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
