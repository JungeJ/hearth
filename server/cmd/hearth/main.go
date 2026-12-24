package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"syscall"
	"time"
	_ "time/tzdata" // embedded timezone database (alpine images have none)

	"github.com/JungeJ/hearth/server/internal/api"
	"github.com/JungeJ/hearth/server/internal/config"
	"github.com/JungeJ/hearth/server/internal/store"
)

var version = "dev"

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	if cfg.Version == "dev" && version != "" {
		cfg.Version = version
	}
	logger := newLogger(cfg.LogLevel)

	st, err := store.OpenNoMigrate(cfg.DBPath, cfg.DataDir)
	if err != nil {
		logger.Error("open db", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	// Pre-migrate backup: only when a database already exists.
	if _, statErr := os.Stat(cfg.DBPath); statErr == nil {
		dir := filepath.Join(cfg.DataDir, "backups")
		out := filepath.Join(dir, "pre-migrate-"+time.Now().UTC().Format("20060102T150405Z")+".db")
		if err := st.Backup(context.Background(), out); err != nil {
			logger.Warn("pre-migrate backup failed", "err", err)
		} else {
			pruneGlob(dir, "pre-migrate-*.db", 3)
			logger.Info("pre-migrate backup", "path", out)
		}
	}
	if err := st.Migrate(); err != nil {
		logger.Error("migrate", "err", err)
		os.Exit(1)
	}

	srv := api.New(cfg, st, logger)
	go func() { // one-time re-encode of avatars stored before the 256x256 rule
		if kept, removed := srv.NormalizeAvatars(context.Background()); kept+removed > 0 {
			logger.Info("avatars normalized", "kept", kept, "removed", removed)
		}
	}()
	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		// No ReadTimeout/WriteTimeout here: they would also apply to hijacked WebSocket
		// connections and the long private-map responses. api.deadlineMW sets per-request
		// deadlines with http.ResponseController instead.
	}
	var metricsServer *http.Server
	if cfg.MetricsAddr != "" {
		metricsServer = &http.Server{Addr: cfg.MetricsAddr, Handler: srv.MetricsHandler(), ReadHeaderTimeout: 10 * time.Second}
		go func() {
			logger.Info("metrics listening", "addr", cfg.MetricsAddr)
			if err := metricsServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				logger.Error("metrics server", "err", err)
			}
		}()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go srv.RunPendingSweeper(ctx)
	go srv.RunDBWatchdog(ctx)
	go srv.RunPhoneWatch(ctx)
	retentionDone := make(chan struct{})
	go func() {
		defer close(retentionDone)
		retentionLoop(ctx, st, cfg.RetentionDays, logger)
	}()

	go func() {
		logger.Info("hearth listening", "addr", cfg.ListenAddr, "version", cfg.Version)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("http server", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
	if metricsServer != nil {
		_ = metricsServer.Shutdown(shutdownCtx)
	}
	srv.Close() // hangs up WebSockets, waits (bounded) for in-flight pushes, stops a map download
	select {    // the retention prune may be mid-DELETE: let it finish before the DB closes
	case <-retentionDone:
	case <-shutdownCtx.Done():
		logger.Warn("retention loop did not stop in time")
	}
	logger.Info("stopped")
}

func retentionLoop(ctx context.Context, st *store.Store, defaultDays int, logger *slog.Logger) {
	run := func() {
		counts, err := st.Prune(ctx, time.Now().Unix(), defaultDays)
		if err != nil {
			logger.Warn("retention prune failed", "err", err)
			return
		}
		logger.Info("retention prune", "deleted", fmt.Sprint(counts))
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

func pruneGlob(dir, pattern string, keep int) {
	matches, _ := filepath.Glob(filepath.Join(dir, pattern))
	sort.Strings(matches)
	for len(matches) > keep {
		_ = os.Remove(matches[0])
		matches = matches[1:]
	}
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
}
