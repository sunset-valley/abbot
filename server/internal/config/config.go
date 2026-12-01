// Package config reads the server's environment once and hands typed values
// to the rest of the program. No other package reads the environment.
package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config holds the server settings.
type Config struct {
	// Addr is the HTTP listen address.
	Addr string
	// DataDir holds the SQLite database and, later, room files and the wiki.
	DataDir string
	// WebDir holds the built web assets. Empty disables static serving, which
	// is how `make dev` runs (Vite serves the web app and proxies the API).
	WebDir string
	// OwnerPassword is the single owner's login password. Required.
	OwnerPassword string
	// Slack bridge settings; all three or none. SlackOwnerID is the owner's
	// Slack member ID, the only user the bridge listens to.
	SlackAppToken string
	SlackBotToken string
	SlackOwnerID  string
	// WikiIdle is how long a room must be quiet before the librarian reads
	// it (BOT_WIKI_IDLE, a Go duration; default 10m).
	WikiIdle time.Duration
	// RoomAutoTurns caps the turns a room starts on its own (agent mentions,
	// task wakes) between two owner messages (BOT_ROOM_AUTO_TURNS; default
	// 20).
	RoomAutoTurns int
	// Google OAuth client for connections (Gmail, Calendar); both or neither.
	GoogleClientID     string
	GoogleClientSecret string
	// PublicURL is the address the owner opens the web app at, such as
	// https://bot.ihugo.cc (BOT_PUBLIC_URL). OAuth redirects come back to
	// it, so it must match the redirect URI registered with Google.
	PublicURL string
}

// GoogleEnabled reports whether Google connections can be made.
func (c Config) GoogleEnabled() bool { return c.GoogleClientID != "" }

// SlackEnabled reports whether the Slack bridge is configured.
func (c Config) SlackEnabled() bool { return c.SlackAppToken != "" }

// DatabasePath is the SQLite file inside DataDir.
func (c Config) DatabasePath() string {
	return filepath.Join(c.DataDir, "bot.db")
}

// Load reads the server configuration from the environment, applying
// defaults.
func Load() (Config, error) {
	return load(os.Getenv)
}

// DataDir returns the data directory alone, for maintenance commands that do
// not serve requests and so need no password.
func DataDir() string {
	if d := os.Getenv("BOT_DATA_DIR"); d != "" {
		return d
	}
	return defaultDataDir
}

const defaultDataDir = "data"

func load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Addr:    getenv("BOT_ADDR"),
		DataDir: getenv("BOT_DATA_DIR"),
		WebDir:  getenv("BOT_WEB_DIR"),

		OwnerPassword: getenv("BOT_OWNER_PASSWORD"),

		SlackAppToken: getenv("BOT_SLACK_APP_TOKEN"),
		SlackBotToken: getenv("BOT_SLACK_BOT_TOKEN"),
		SlackOwnerID:  getenv("BOT_SLACK_OWNER_ID"),

		GoogleClientID:     getenv("BOT_GOOGLE_CLIENT_ID"),
		GoogleClientSecret: getenv("BOT_GOOGLE_CLIENT_SECRET"),
		PublicURL:          strings.TrimRight(getenv("BOT_PUBLIC_URL"), "/"),
	}
	if (cfg.GoogleClientID == "") != (cfg.GoogleClientSecret == "") {
		return Config{}, fmt.Errorf("set both BOT_GOOGLE_CLIENT_ID and BOT_GOOGLE_CLIENT_SECRET, or neither")
	}
	if cfg.GoogleClientID != "" && cfg.PublicURL == "" {
		return Config{}, fmt.Errorf("BOT_PUBLIC_URL is required with BOT_GOOGLE_CLIENT_ID (OAuth redirects come back to it)")
	}
	if cfg.PublicURL != "" {
		u, err := url.Parse(cfg.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return Config{}, fmt.Errorf("BOT_PUBLIC_URL %q is not an http(s) URL", cfg.PublicURL)
		}
	}
	slack := 0
	for _, v := range []string{cfg.SlackAppToken, cfg.SlackBotToken, cfg.SlackOwnerID} {
		if v != "" {
			slack++
		}
	}
	if slack != 0 && slack != 3 {
		return Config{}, fmt.Errorf("set all of BOT_SLACK_APP_TOKEN, BOT_SLACK_BOT_TOKEN and BOT_SLACK_OWNER_ID, or none")
	}
	if cfg.OwnerPassword == "" {
		return Config{}, fmt.Errorf("BOT_OWNER_PASSWORD is required")
	}
	cfg.WikiIdle = 10 * time.Minute
	if v := getenv("BOT_WIKI_IDLE"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Second {
			return Config{}, fmt.Errorf("BOT_WIKI_IDLE %q is not a duration like 10m", v)
		}
		cfg.WikiIdle = d
	}
	cfg.RoomAutoTurns = 20
	if v := getenv("BOT_ROOM_AUTO_TURNS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("BOT_ROOM_AUTO_TURNS %q is not a positive number", v)
		}
		cfg.RoomAutoTurns = n
	}
	if cfg.Addr == "" {
		cfg.Addr = ":8091"
	}
	if cfg.DataDir == "" {
		cfg.DataDir = defaultDataDir
	}
	if cfg.WebDir != "" {
		info, err := os.Stat(cfg.WebDir)
		if err != nil || !info.IsDir() {
			return Config{}, fmt.Errorf("BOT_WEB_DIR %q is not a directory", cfg.WebDir)
		}
	}
	return cfg, nil
}
