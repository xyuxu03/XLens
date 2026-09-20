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
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/config"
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

// runServe starts the HTTP server. The Scanner Platform (scheduler/queue/worker,
// REST, MCP) is being built on internal/scanner; only health is served until
// those land. See docs/architecture.md and docs/development-plan.md.
func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	c := loadConfig(fs)
	log := setupLog(c)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := storage.Migrate(ctx, c.Database.DSN); err != nil {
		log.Error("migration failed", "err", err)
		os.Exit(1)
	}

	router := gin.New()
	router.Use(gin.Recovery())
	health := func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "version": version})
	}
	router.GET("/health", health)
	router.GET("/api/v1/health", health)

	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           router,
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		log.Info("xlens listening (scanner core pending)", "addr", c.Listen, "version", version)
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
	log.Info("stopped")
}
