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
	"github.com/xyuxu/xlens/internal/adapter/capture"
	"github.com/xyuxu/xlens/internal/adapter/dnsx"
	"github.com/xyuxu/xlens/internal/adapter/ffuf"
	"github.com/xyuxu/xlens/internal/adapter/fingerprintx"
	"github.com/xyuxu/xlens/internal/adapter/httpx"
	"github.com/xyuxu/xlens/internal/adapter/interactsh"
	"github.com/xyuxu/xlens/internal/adapter/katana"
	"github.com/xyuxu/xlens/internal/adapter/mapcidr"
	"github.com/xyuxu/xlens/internal/adapter/massdns"
	"github.com/xyuxu/xlens/internal/adapter/naabu"
	"github.com/xyuxu/xlens/internal/adapter/nuclei"
	"github.com/xyuxu/xlens/internal/adapter/subfinder"
	"github.com/xyuxu/xlens/internal/adapter/tlsx"
	"github.com/xyuxu/xlens/internal/api"
	"github.com/xyuxu/xlens/internal/auth"
	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/config"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/dirs"
	"github.com/xyuxu/xlens/internal/discovery"
	"github.com/xyuxu/xlens/internal/logging"
	xlmcp "github.com/xyuxu/xlens/internal/mcp"
	"github.com/xyuxu/xlens/internal/resources"
	"github.com/xyuxu/xlens/internal/scanner/cancel"
	"github.com/xyuxu/xlens/internal/scanner/count"
	"github.com/xyuxu/xlens/internal/scanner/exec"
	"github.com/xyuxu/xlens/internal/scanner/merger"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/planner"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/scanner/queue"
	"github.com/xyuxu/xlens/internal/scanner/rate"
	"github.com/xyuxu/xlens/internal/scanner/scheduler"
	"github.com/xyuxu/xlens/internal/scanner/worker"
	"github.com/xyuxu/xlens/internal/service"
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

// boot assembles the runtime environment per ADR 0007: resolve the directory
// layout (explicit root > portable > platform standard), locate or generate
// the config, and start dual-writer (stderr + rotating file) logging. args is
// the flag slice of the running mode (may be nil for the bare web run).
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
		// First run with no config anywhere: release the yaml beside the
		// binary (portable, Spring-Boot-style project directory) when that
		// directory is writable — config/, data/, logs/, cache/ all live
		// there from then on. Otherwise fall back to the resolved layout
		// (XDG or --data-dir), whose failure carries the writable-root hint.
		target := layout.ConfigPath()
		if !layout.Portable && explicit == "" {
			if binDir, berr := dirs.ExecDir(); berr == nil {
				cfgDir := filepath.Join(binDir, "config")
				if err := os.MkdirAll(cfgDir, 0o750); err == nil {
					if probe, perr := os.CreateTemp(cfgDir, ".write-probe*"); perr == nil {
						name := probe.Name()
						_ = probe.Close()
						_ = os.Remove(name)
						layout = dirs.LayoutUnder(binDir, true)
						target = layout.ConfigPath()
					}
				}
			}
		}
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

	// config data_dir acts as the explicit root when no stronger override
	// and no portable marker applied.
	if explicit == "" && !layout.Portable && c.DataDir != "" {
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
	authSvc   *auth.Service
	mcpTokens *auth.MCPTokenService
	sch       *scheduler.Scheduler
	wpool     *worker.Pool
	execs     map[string]model.Executor
	rateCtl   *rate.Controller
	oob       *service.OOBService
	workers   chan struct{} // closed when the worker pool drains
	closeFns  []func()
}

// buildRuntime wires storage, rate, planner, queue, executors (real PD
// adapters behind typed executors), emit factory, scheduler and worker pool,
// then starts the background loops.
func buildRuntime(ctx context.Context, c *config.Config, layout *dirs.Layout, log *slog.Logger) (*runtime, error) {
	db, err := storage.Connect(ctx, dbPath(c, layout))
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
	execs, closers, vulnConfigured, err2 := buildExecutors(c, layout, store, rateCtl, asnAd, log)
	if err2 != nil {
		rateCtl.Close()
		_ = db.Close()
		return nil, fmt.Errorf("build executors: %w", err2)
	}
	// Wire the available capabilities into the scheduler so optional stages
	// whose capability has no executor (e.g. fuzz when ffuf is not installed)
	// are auto-skipped instead of hanging the scan.
	sch.WithCapabilities(execCaps(execs))
	var asnResolver capability.ASNResolver
	if asnAd != nil {
		asnResolver = asnAd
	}
	var oob *service.OOBService
	if c.OOB.Enabled {
		oobDetector := interactsh.New(interactsh.Config{
			ServerURL:    c.OOB.ServerURL,
			Token:        c.OOB.Token,
			PollInterval: c.OOB.PollInterval,
		}, log)
		oob = service.NewOOBService(oobDetector, log)
		log.Info("oob component enabled", "server", c.OOB.ServerURL)
	} else {
		oob = service.NewOOBService(nil, log)
	}
	if oob.Enabled() {
		go trimOOB(ctx, oob, c.OOB.SessionTTL, log)
	}

	emit := service.NewEmitFactory(store, store, findings, log)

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

	svc := service.New(store, store, store, pl, sch, asnResolver, oob, c.Proxy.URL, log)
	svc.SubfinderConfigured = subfinder.ProvidersConfigured(c.Adapters.Subfinder.ProviderConfig)
	if !svc.SubfinderConfigured {
		// Subdomain coverage is the root of the whole discovery chain; weak
		// coverage here degrades everything downstream. Surface it loudly at
		// boot (and via /capabilities → MCP list_capabilities) rather than
		// letting an agent discover the gap mid-run.
		log.Warn("subfinder has NO provider credentials — subdomain coverage will be weak",
			"hint", "set adapters.subfinder.provider_config to a provider-config.yaml with API keys "+
				"(e.g. chaos, virustotal, shodan, github, securitytrails — see https://docs.projectdiscovery.io/opensource/subfinder/install#post-installation-configuration), "+
				"or drop the file at ~/.config/projectdiscovery/provider-config.yaml")
	}
	svc.VulnConfigured = vulnConfigured
	if ns, ok := any(store).(model.NotifyStore); ok {
		svc.Notifications = service.NewNotificationService(ns, store, svc.Scans, c.Notify.ConsoleURL, log).WithAudit(svc.Audit)
		go svc.Notifications.Run(ctx)
	}
	if svc.Schedules != nil {
		go runSchedules(ctx, svc.Schedules, log)
	}

	// Traffic capture (ADR 0012): an embedded MITM forward proxy capturing
	// live traffic into the attribution project's endpoint table. Opt-in
	// (proxy.capture_enabled); boot fails on an unresolvable capture
	// project — the operator must create it first (fail-fast, no silent
	// drops).
	if c.Proxy.CaptureEnabled {
		cs, err := startCapture(ctx, c, layout, store, svc, log)
		if err != nil {
			return nil, fmt.Errorf("traffic capture: %w", err)
		}
		svc.Capture = service.NewCaptureService(cs)
		closers = append(closers, cs.Close)
	}

	mcpTokens := auth.NewMCPTokenService(store)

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
		authSvc:   authSvc,
		mcpTokens: mcpTokens,
		sch:       sch,
		wpool:     wpool,
		execs:     execs,
		rateCtl:   rateCtl,
		oob:       oob,
		workers:   workers,
		closeFns:  append([]func(){func() { _ = db.Close() }}, closers...),
	}, nil
}

func (rt *runtime) close(log *slog.Logger) {
	if rt.oob != nil {
		rt.oob.Close()
	}
	rt.rateCtl.Close()
	for _, fn := range rt.closeFns {
		fn()
	}
	_ = log
}

// startCapture resolves the attribution project, builds the capture service
// (CA load/generate on first boot) and starts the MITM listener (ADR 0012).
func startCapture(ctx context.Context, c *config.Config, layout *dirs.Layout, store *storage.Store, svc *service.Services, log *slog.Logger) (*capture.Service, error) {
	projID, err := svc.Projects.ResolveID(ctx, c.Proxy.CaptureProject)
	if err != nil {
		return nil, fmt.Errorf("resolve capture project %q: %w", c.Proxy.CaptureProject, err)
	}
	proj, err := svc.Projects.Get(ctx, projID)
	if err != nil {
		return nil, fmt.Errorf("load capture project: %w", err)
	}
	scope, err := merger.NewScope(proj.ScopeDomains, proj.ScopeCIDRs)
	if err != nil {
		return nil, fmt.Errorf("capture scope: %w", err)
	}
	if host, _, err := net.SplitHostPort(c.Proxy.CaptureListen); err == nil && host != "127.0.0.1" && host != "localhost" && host != "::1" {
		// The proxy itself has no authentication; non-loopback binding is an
		// explicit operator choice with real exposure.
		log.Warn("traffic capture listens on a non-loopback address — the proxy has NO authentication", "listen", c.Proxy.CaptureListen)
	}
	cs, err := capture.New(capture.Config{
		Listen:    c.Proxy.CaptureListen,
		CADir:     filepath.Join(layout.Data, "capture-ca"),
		ProjectID: projID,
		Scope:     scope,
	}, store, log)
	if err != nil {
		return nil, err
	}
	if err := cs.Start(); err != nil {
		return nil, fmt.Errorf("listen %s: %w", c.Proxy.CaptureListen, err)
	}
	log.Info("traffic capture enabled",
		"listen", c.Proxy.CaptureListen, "project", proj.Name,
		"ca_dir", filepath.Join(layout.Data, "capture-ca"),
		"hint", "install the CA via GET /api/v1/capture/ca to decrypt HTTPS")
	return cs, nil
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
	router.Use(gin.Recovery(), api.SecurityHeaders())
	api.New(rt.svc, rt.authSvc, c.Token).WithMCPTokens(rt.mcpTokens).Mount(router)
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
	// "同一 Bearer" accepts either the static master token (agents) or a
	// console JWT (audit P1-3).
	mcpHandler := xlmcp.HTTPHandler(rt.svc, version.Version)
	router.Any("/mcp", func(gc *gin.Context) {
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
		gc.Request = gc.Request.WithContext(audit.WithActor(gc.Request.Context(), p.Username, kind))
		mcpHandler.ServeHTTP(gc.Writer, gc.Request)
	})

	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           router,
		ReadHeaderTimeout: 30 * time.Second,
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
	if err := xlmcp.ServeStdio(ctx, rt.svc, version.Version); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("mcp stdio", "err", err)
		os.Exit(1)
	}
	log.Info("stopped")
}

// buildExecutors wires the PD adapters behind typed executors with base
// queries derived from the platform config. PD parameters never cross this
// boundary (architecture §12). asnAd is shared with the service layer (AS
// pre-resolution for scan_asn).
func buildExecutors(c *config.Config, layout *dirs.Layout, outputs exec.OutputStore, rateCtl *rate.Controller, asnAd *asn.Adapter, log *slog.Logger) (map[string]model.Executor, []func(), bool, error) {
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
		return nil, nil, false, err
	}
	// Optional massdns bulk accelerator (ADR 0012 §B): opt-in via
	// adapters.brute.massdns_path; batches ≥ 200 names route through the
	// binary, hits are enriched natively. Failures fall back inside the
	// adapter.
	if mp := c.Adapters.Brute.MassdnsPath; mp != "" {
		dnsAd.WithAccelerator(massdns.New(mp, log), 200)
		log.Info("massdns bulk accelerator enabled", "path", mp, "min_batch", 200)
	}
	httpAd := httpx.New(httpx.Config{}, log)
	tlsAd, err := tlsx.New(tlsx.Config{}, log)
	if err != nil {
		return nil, nil, false, err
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
		OOBEnabled:           c.OOB.Enabled,
		OOBServerURL:         c.OOB.ServerURL,
		OOBToken:             c.OOB.Token,
		RestrictLocalNetwork: c.Adapters.Nuclei.RestrictLocalNetwork,
	}, log)
	closers = append(closers, vulnAd.Close)
	genAd := alterx.New(log)
	// Per-scan capture driver (ADR 0013): lazily opens ephemeral MITM
	// windows for traffic_capture stages; shares the CA trust anchor with
	// the global capture service. Bounded concurrent sessions.
	captureDrv := capture.NewDriver(filepath.Join(layout.Data, "capture-ca"), capture.DefaultMaxSessions, log)
	// Active subdomain bruteforce wordlist: config file path or the embedded
	// curated set (P2, ADR 0009 brute stage).
	bruteWords, err := discovery.LoadBruteWords(c.Adapters.Brute.Wordlist)
	if err != nil {
		log.Warn("brute wordlist load failed, using embedded default", "err", err)
		bruteWords = discovery.DefaultBruteWords()
	}
	extractAd := apiextract.New(apiextract.Config{}, log)
	// Optional ffuf directory/content fuzzer (exec binary, mirroring massdns):
	// absent binary_path → the fuzz capability is dropped from the exec map
	// below; the web/full strategies' optional fuzz stage then no-ops.
	ffufAd := ffuf.New(ffuf.Config{
		BinaryPath: c.Adapters.Ffuf.BinaryPath,
		Wordlist:   c.Adapters.Ffuf.Wordlist,
		Extensions: c.Adapters.Ffuf.Extensions,
		Threads:    c.Adapters.Ffuf.Threads,
		MaxTime:    c.Adapters.Ffuf.Timeout,
	}, log)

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
			Wordlist: strings.Join(bruteWords, ","),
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
			Headless:       c.Adapters.Katana.Headless,
		})).WithOutputs(outputs).WithRate(rateCtl, rate.ClassQPS),
		"traffic_capture": exec.TrafficCapture(crawlAd, captureDrv, exec.CrawlQuery(policy.ExecutionPolicy{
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
		"fuzz": exec.Fuzz(ffufAd, exec.FuzzQuery(policy.ExecutionPolicy{
			Timeout: c.Engine.DefaultTimeout,
		}, policy.FuzzOptions{
			Wordlist:   c.Adapters.Ffuf.Wordlist,
			Extensions: c.Adapters.Ffuf.Extensions,
			Threads:    c.Adapters.Ffuf.Threads,
			MaxTimeSec: int(c.Adapters.Ffuf.Timeout.Seconds()),
		})).WithRate(rateCtl, rate.ClassQPS),
	}
	if asnAd == nil {
		// No ASN resolver (adapter init failed): drop the capability instead
		// of wiring a nil executor.
		delete(execs, "asn_resolve")
	}
	if !ffufAd.Configured() {
		// No ffuf binary: drop the fuzz capability so the optional fuzz stage
		// in web/full strategies no-ops (no silent failures).
		delete(execs, "fuzz")
		log.Info("ffuf not configured; fuzz stage disabled (set adapters.ffuf.binary_path to enable)")
	}
	return execs, closers, vulnConfigured, nil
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

// resolveNucleiTemplateDirs implements the four-level template-directory
// resolution so vuln_scan never silently runs with zero templates (the P0
// "empty success" trap — a bare `go build` has no embedded bundle, and the old
// code only logged a Warn before proceeding). Returns the merged directory
// list and whether any templates are actually available.
//
// Priority (each level may contribute; directories are deduped):
//  1. adapters.nuclei.template_dirs — explicit operator config (e.g. a local
//     nuclei-templates checkout; nuclei loads recursively so subdirs work).
//  2. user template dir — adapters.nuclei.user_template_dir, or the default
//     convention <data>/resources/nuclei-templates/ when that exists and
//     contains at least one .yaml (lets operators drop templates without
//     touching config).
//  3. embedded bundle — resources.Ensure (release build packs a tarball).
//  4. none — loud Error with actionable guidance; vulnConfigured=false so
//     /capabilities and MCP can mark the vuln capability unavailable instead
//     of letting a vuln scan return an empty result set.
func resolveNucleiTemplateDirs(c *config.Config, layout *dirs.Layout, log *slog.Logger) ([]string, bool) {
	var dirs []string
	seen := make(map[string]struct{})
	add := func(d string) {
		d = filepath.Clean(d)
		if d == "" {
			return
		}
		if _, ok := seen[d]; ok {
			return
		}
		seen[d] = struct{}{}
		dirs = append(dirs, d)
	}

	// Level 1: explicit config (operator's chosen path, e.g. a full
	// nuclei-templates checkout — subdirs are loaded recursively by the SDK).
	for _, d := range c.Adapters.Nuclei.TemplateDirs {
		add(d)
	}

	// Level 2: user template directory (configured, or the default convention
	// path when it exists and holds templates). This lets an operator copy a
	// nuclei-templates release into <data>/resources/nuclei-templates/ with no
	// config edit; the recursive load walks its http/ dns/ dast/ ... subdirs.
	userDir := c.Adapters.Nuclei.UserTemplateDir
	if userDir == "" {
		userDir = filepath.Join(layout.Data, "resources", "nuclei-templates")
	}
	if hasYAMLFiles(userDir) {
		add(userDir)
		if c.Adapters.Nuclei.UserTemplateDir == "" {
			log.Info("nuclei user templates auto-discovered", "dir", userDir)
		} else {
			log.Info("nuclei user templates configured", "dir", userDir)
		}
	}

	// Level 3: embedded bundle (release build). Only when nothing above
	// contributed, so an operator's explicit dirs are not shadowed.
	if len(dirs) == 0 {
		if released, err := resources.Ensure(layout.Data); err != nil {
			log.Warn("template release failed", "err", err)
		} else if released != "" {
			add(released)
			b := resources.Inspect()
			log.Info("embedded nuclei templates released", "dir", released, "version", b.Version, "size_mb", b.Size/1024/1024)
		}
	}

	// Level 4: none available — loud error so the operator notices now, not
	// after a vuln scan returns zero findings.
	if len(dirs) == 0 {
		log.Error("nuclei has NO templates — vuln_scan will return zero findings",
			"hint", "copy a nuclei-templates release into <data>/resources/nuclei-templates/ (nuclei loads subdirs recursively), "+
				"or set adapters.nuclei.template_dirs to a checkout path, or build with `make release` to embed the bundle")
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
	found := false
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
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
func runSchedules(ctx context.Context, sched *service.ScheduleService, log *slog.Logger) {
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

// trimOOB periodically reclaims OOB sessions idle past their TTL (audit P2-5).
func trimOOB(ctx context.Context, oob *service.OOBService, ttl time.Duration, log *slog.Logger) {
	defer func() {
		if r := recover(); r != nil {
			log.Error("oob trim panic", "panic", r)
		}
	}()
	if ttl <= 0 {
		ttl = time.Hour
	}
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			oob.Trim(ttl)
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
