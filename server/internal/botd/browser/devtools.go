package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ServerName is the MCP server name every provider sees, so its tools are
// mcp__bot-browser__new_page and so on.
const ServerName = "bot-browser"

// Environment botd sets on agy, whose global MCP config cannot carry
// per-turn arguments; the launcher inherits it.
const (
	EnvAgent = "BOT_AGENT_ID"
	EnvDir   = "BOT_ROOM_DIR"
	EnvHome  = "BOTD_HOME"
	// EnvDevTools overrides where chrome-devtools-mcp is.
	EnvDevTools = "BOT_CHROME_DEVTOOLS_MCP"
)

var safeAgentID = regexp.MustCompile(`^[a-z]+_[0-9a-f]{32}$`)

// binDirs are where npm, Homebrew and the usual Node managers put global
// commands. botd often runs under launchd with a bare PATH, so it looks
// there too.
func binDirs() []string {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	if home, err := os.UserHomeDir(); err == nil {
		for _, d := range []string{".npm-global/bin", ".local/bin", ".volta/bin", ".bun/bin", ".local/share/fnm/aliases/default/bin"} {
			dirs = append(dirs, filepath.Join(home, d))
		}
	}
	return dirs
}

func findIn(dirs []string, name string) string {
	for _, d := range dirs {
		if d == "" {
			continue
		}
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// DevTools is the computer's Chrome DevTools MCP install.
type DevTools struct {
	Path string // chrome-devtools-mcp
	Node string // the node that runs it
}

// FindDevTools locates chrome-devtools-mcp and a Node new enough to run it.
// The error says what is missing, for Settings.
func FindDevTools(ctx context.Context) (DevTools, error) {
	path := os.Getenv(EnvDevTools)
	if path == "" {
		path = findIn(binDirs(), "chrome-devtools-mcp")
	}
	if path == "" {
		return DevTools{}, errors.New("chrome-devtools-mcp is not installed")
	}
	// npm puts the command next to the node that installed it.
	node := findIn(append([]string{filepath.Dir(path)}, binDirs()...), "node")
	if node == "" {
		return DevTools{}, errors.New("Node is not installed")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, node, "--version").Output()
	if err != nil {
		return DevTools{}, fmt.Errorf("could not run %s: %w", node, err)
	}
	if v := strings.TrimSpace(string(out)); !nodeSupported(v) {
		return DevTools{}, fmt.Errorf("Node %s is too old; chrome-devtools-mcp needs 20.19+", strings.TrimPrefix(v, "v"))
	}
	return DevTools{Path: path, Node: node}, nil
}

// nodeSupported matches chrome-devtools-mcp's engines field:
// ^20.19 || ^22.12 || >=23.
func nodeSupported(v string) bool {
	parts := strings.SplitN(strings.TrimPrefix(v, "v"), ".", 3)
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	switch {
	case major >= 23:
		return true
	case major == 22:
		return minor >= 12
	case major == 20:
		return minor >= 19
	}
	return false
}

// DevToolsArgs are the chrome-devtools-mcp options for one turn: attach to
// the running agent Chrome, keep files in the agent's room folder, open
// pages in the background so agents never steal focus, no telemetry, and
// only the input, navigation, network and debugging tools.
func DevToolsArgs(browserURL, dir string) []string {
	return []string{
		"--browser-url", browserURL,
		"--filesystem-root", dir,
		"--background-new-pages",
		"--no-usage-statistics",
		"--no-performance-crux",
		"--no-category-emulation",
		"--no-category-performance",
		"--no-category-memory",
		"--no-file-navigations",
	}
}

// Launch is `botd browser-mcp`, the stdio MCP server a provider CLI starts
// during a turn. It makes sure the agent Chrome runs, then replaces itself
// with chrome-devtools-mcp attached to it, in the room folder. Outside a bot
// turn, or without chrome-devtools-mcp, it serves no tools, so a CLI that
// registered it globally (agy) still starts cleanly.
func Launch(ctx context.Context, chrome Chrome, agentID, dir, version string, log io.Writer) error {
	if agentID == "" {
		return serveEmpty(os.Stdin, os.Stdout, version)
	}
	if !safeAgentID.MatchString(agentID) {
		return fmt.Errorf("invalid agent id %q", agentID)
	}
	if !filepath.IsAbs(chrome.Home) || !filepath.IsAbs(dir) {
		return errors.New("botd home and the room folder must be absolute paths")
	}
	dt, err := FindDevTools(ctx)
	if err != nil {
		fmt.Fprintln(log, "bot-browser:", err)
		return serveEmpty(os.Stdin, os.Stdout, version)
	}
	browserURL, err := chrome.BrowserURL(ctx)
	if err != nil {
		return err
	}
	// Relative file paths (screenshots/...) land in the room folder.
	if err := os.Chdir(dir); err != nil {
		return err
	}
	argv := append([]string{dt.Path}, DevToolsArgs(browserURL, dir)...)
	return syscall.Exec(dt.Path, argv, withPath(os.Environ(), filepath.Dir(dt.Node)))
}

// withPath puts dir first on the environment's PATH, replacing the entry
// rather than adding a second one: getenv returns the first match, so the
// `#!/usr/bin/env node` line of chrome-devtools-mcp finds this node even
// under launchd's bare PATH.
func withPath(env []string, dir string) []string {
	out := make([]string, 0, len(env)+1)
	path := dir
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			if path == dir && v != "" {
				path = dir + string(os.PathListSeparator) + v
			}
			continue
		}
		out = append(out, kv)
	}
	return append(out, "PATH="+path)
}

// serveEmpty is an MCP server with no tools, over newline-delimited
// JSON-RPC on stdio.
func serveEmpty(r io.Reader, w io.Writer, version string) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	enc := json.NewEncoder(w)
	for sc.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil || len(req.ID) == 0 || string(req.ID) == "null" {
			continue // notifications need no answer
		}
		resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		switch req.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			json.Unmarshal(req.Params, &p)
			if p.ProtocolVersion == "" {
				p.ProtocolVersion = "2025-06-18"
			}
			resp["result"] = map[string]any{
				"protocolVersion": p.ProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": ServerName, "version": version},
			}
		case "ping":
			resp["result"] = map[string]any{}
		case "tools/list":
			resp["result"] = map[string]any{"tools": []any{}}
		default:
			resp["error"] = map[string]any{"code": -32601, "message": "method not found"}
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}
