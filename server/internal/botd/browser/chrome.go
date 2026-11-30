package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Chrome is the computer's agent browser: one Chrome process with a
// dedicated profile under botd's home, separate from the owner's own Chrome.
type Chrome struct {
	Home string // botd home (~/.bot)
}

// Profile is the Chrome user data directory shared by every agent.
func (c Chrome) Profile() string { return filepath.Join(c.Home, "chrome-profile") }

func (c Chrome) stateDir() string { return filepath.Join(c.Home, "browser") }

// chromePath finds the Chrome binary. BOT_CHROME overrides it.
func chromePath() (string, error) {
	if p := os.Getenv("BOT_CHROME"); p != "" {
		return p, nil
	}
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		}
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates, filepath.Join(home, "Applications/Google Chrome.app/Contents/MacOS/Google Chrome"))
		}
	default:
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
			if p, err := exec.LookPath(name); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("Google Chrome is not installed on this computer")
}

// Endpoint returns the browser WebSocket URL of the running agent Chrome, or
// an error if it is not running.
func (c Chrome) Endpoint(ctx context.Context) (string, error) {
	_, url, err := c.running(ctx)
	return url, err
}

// running returns the debugging port and browser WebSocket URL of the
// running agent Chrome. Chrome writes the port it picked to
// DevToolsActivePort in the profile.
func (c Chrome) running(ctx context.Context) (string, string, error) {
	data, err := os.ReadFile(filepath.Join(c.Profile(), "DevToolsActivePort"))
	if err != nil {
		return "", "", errors.New("the agent browser is not running")
	}
	port, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	port = strings.TrimSpace(port)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/json/version", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", errors.New("the agent browser is not running")
	}
	defer res.Body.Close()
	var v struct {
		URL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(res.Body).Decode(&v); err != nil || v.URL == "" {
		return "", "", errors.New("the agent browser did not answer")
	}
	return port, v.URL, nil
}

// BrowserURL starts the agent Chrome if needed and returns its HTTP
// debugging address, which Chrome DevTools MCP attaches to.
func (c Chrome) BrowserURL(ctx context.Context) (string, error) {
	if _, err := c.Ensure(ctx); err != nil {
		return "", err
	}
	port, _, err := c.running(ctx)
	if err != nil {
		return "", err
	}
	return "http://127.0.0.1:" + port, nil
}

// Ensure starts the agent Chrome if it is not running and returns its
// endpoint. Chrome starts in its own session, so stopping the turn (which
// kills the provider's process group) leaves it and the other agents'
// pages alone.
func (c Chrome) Ensure(ctx context.Context) (string, error) {
	if url, err := c.Endpoint(ctx); err == nil {
		return url, nil
	}
	if err := os.MkdirAll(c.stateDir(), 0o700); err != nil {
		return "", err
	}
	unlock, err := lockFile(ctx, filepath.Join(c.stateDir(), "launch.lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	if url, err := c.Endpoint(ctx); err == nil {
		return url, nil // another process started it while we waited
	}
	bin, err := chromePath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(c.Profile(), 0o700); err != nil {
		return "", err
	}
	os.Remove(filepath.Join(c.Profile(), "DevToolsActivePort")) // stale after a crash
	cmd := exec.Command(bin,
		"--user-data-dir="+c.Profile(),
		"--remote-debugging-port=0",
		"--no-first-run",
		"--no-default-browser-check",
		// Agents work in background pages nobody looks at; keep them rendering.
		"--disable-backgrounding-occluded-windows",
		"--disable-renderer-backgrounding",
		"--disable-background-timer-throttling",
		"about:blank",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start Chrome: %w", err)
	}
	go cmd.Wait() // reap it if it exits while this process lives
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if url, err := c.Endpoint(ctx); err == nil {
			return url, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return "", errors.New("Chrome started but did not open its debugging port")
}

// lockFile takes an exclusive advisory lock, waiting until ctx ends.
func lockFile(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, errors.New("another process is starting the agent browser")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Installed reports whether Chrome is available for agents.
func Installed() bool {
	_, err := chromePath()
	return err == nil
}

// AgyRegistered reports whether botd's browser server is in agy's global MCP
// config (see `botd agy-browser on`).
func AgyRegistered() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	data, err := os.ReadFile(filepath.Join(home, ".gemini", "config", "mcp_config.json"))
	if err != nil {
		return false
	}
	var cfg struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return false
	}
	_, ok := cfg.MCPServers[ServerName]
	return ok
}
