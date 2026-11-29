// Command bot is the server: web app, API, and (later) the Slack bridge and
// turn dispatcher for botd daemons.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sunset-valley/abbot/server/internal/api"
	"github.com/sunset-valley/abbot/server/internal/config"
	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
	"github.com/sunset-valley/abbot/server/internal/version"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server.exit", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return err
	}
	defer db.Close()
	// Daemon connections did not survive the restart, so neither did the
	// turns they were running.
	if err := db.FailInterruptedTurns(ctx); err != nil {
		return err
	}

	events := hub.New()
	dispatcher := dispatch.New(db, events, logger)
	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: api.New(api.Options{
			Store: db, Hub: events, Dispatcher: dispatcher,
			OwnerPassword: cfg.OwnerPassword, WebDir: cfg.WebDir, Logger: logger,
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	logger.Info("server.started", "addr", cfg.Addr, "version", version.Version, "web_dir", cfg.WebDir)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	logger.Info("server.stopped")
	return nil
}
