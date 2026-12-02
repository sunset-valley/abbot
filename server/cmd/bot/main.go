// Command bot is the server: web app, API, and (later) the Slack bridge and
// turn dispatcher for botd daemons.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sunset-valley/abbot/server/internal/api"
	"github.com/sunset-valley/abbot/server/internal/config"
	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/files"
	"github.com/sunset-valley/abbot/server/internal/gcal"
	"github.com/sunset-valley/abbot/server/internal/gmail"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/slack"
	"github.com/sunset-valley/abbot/server/internal/store"
	"github.com/sunset-valley/abbot/server/internal/version"
)

func main() {
	if len(os.Args) > 1 {
		if err := command(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "bot:", err)
			os.Exit(1)
		}
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server.exit", "error", err)
		os.Exit(1)
	}
}

const usage = `usage: bot [command]

With no command, bot runs the server.

commands:
  backup <dir>   copy the database and data files into a new directory
  version        print the version
`

func command(args []string) error {
	switch args[0] {
	case "backup":
		if len(args) != 2 {
			return errors.New("usage: bot backup <dir>")
		}
		return backup(args[1])
	case "version":
		fmt.Println(version.Version)
		return nil
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// backup copies the database (consistently, while the server runs) and every
// other entry of the data directory into dir, which must not exist yet.
func backup(dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s already exists", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ctx := context.Background()
	dataDir := config.DataDir()
	db, err := store.Open(ctx, filepath.Join(dataDir, "bot.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Backup(ctx, filepath.Join(dir, "bot.db")); err != nil {
		return err
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return err
	}
	destAbs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		// The database and its WAL files are covered by the copy above; the
		// other data (room files, wiki) lives in directories.
		if !e.IsDir() || strings.HasPrefix(e.Name(), "bot.db") {
			continue
		}
		// A backup kept inside the data directory must not copy itself or
		// earlier backups next to it.
		srcAbs, err := filepath.Abs(filepath.Join(dataDir, e.Name()))
		if err != nil {
			return err
		}
		if destAbs == srcAbs || strings.HasPrefix(destAbs, srcAbs+string(filepath.Separator)) {
			continue
		}
		if err := os.CopyFS(filepath.Join(dir, e.Name()), os.DirFS(filepath.Join(dataDir, e.Name()))); err != nil {
			return err
		}
	}
	fmt.Println("Backup written to", dir)
	return nil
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
	dispatcher.AutoTurns = cfg.RoomAutoTurns
	var google *gmail.Client
	var calendar *gcal.Client
	if cfg.GoogleEnabled() {
		google = gmail.New(cfg.GoogleClientID, cfg.GoogleClientSecret)
		calendar = gcal.New()
		dispatcher.Gmail = google
		dispatcher.Calendar = calendar
	}
	wikiCfg := dispatch.DefaultWikiConfig
	wikiCfg.Idle = cfg.WikiIdle
	go dispatcher.RunWiki(ctx, wikiCfg)
	go dispatcher.RunRoutines(ctx)
	go dispatcher.RunMail(ctx)
	go dispatcher.RunMailPoll(ctx)
	roomFiles := files.New(cfg.DataDir)
	opts := api.Options{
		Store: db, Hub: events, Dispatcher: dispatcher, Files: roomFiles,
		OwnerPassword: cfg.OwnerPassword, WebDir: cfg.WebDir, Logger: logger,
		Gmail: google, Calendar: calendar, PublicURL: cfg.PublicURL,
	}
	if cfg.SlackEnabled() {
		bridge := &slack.Bridge{
			Client:     &slack.Client{BaseURL: slack.DefaultBaseURL, AppToken: cfg.SlackAppToken, BotToken: cfg.SlackBotToken},
			Store:      db,
			Hub:        events,
			Dispatcher: dispatcher,
			Files:      roomFiles,
			OwnerID:    cfg.SlackOwnerID,
			Logger:     logger,
		}
		go bridge.Run(ctx)
		opts.Slack = bridge
	}
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.New(opts),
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
