// Package provider runs the agent CLIs (OpenCode and agy) for botd and turns
// their output into protocol events.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// ErrCancelled reports a turn stopped by the owner.
var ErrCancelled = errors.New("cancelled")

// Request is one turn for a provider.
type Request struct {
	Prompt  string
	Session string // provider session to resume; empty starts a new one
	Model   string
	Effort  string // reasoning effort; empty is the CLI's default
	Dir     string // working directory
	// ExtraDirs are more directories the agent may read (the wiki copy).
	ExtraDirs []string
	// WritableDirs are more directories the agent may read and write (its
	// own memory).
	WritableDirs []string
	// Env is added to the CLI's environment.
	Env []string
	// Browser, when set, is the stdio MCP server that gives the agent its
	// browser window. Providers register it under BrowserServer.
	Browser *MCPServer
	// Bot, when set, is botd's bot MCP server (room notes, tasks, routines).
	// Providers register it under BotServer.
	Bot *MCPServer
}

// namedServer is one MCP server of a turn.
type namedServer struct {
	Name   string
	Server *MCPServer
}

// mcpServers lists the turn's MCP servers in a fixed order.
func mcpServers(req Request) []namedServer {
	var out []namedServer
	if req.Browser != nil {
		out = append(out, namedServer{BrowserServer, req.Browser})
	}
	if req.Bot != nil {
		out = append(out, namedServer{BotServer, req.Bot})
	}
	return out
}

// MCPServer is a stdio MCP server command.
type MCPServer struct {
	Command string
	Args    []string
}

// MCP server names providers register.
const (
	BrowserServer = "bot-browser"
	BotServer     = "bot"
)

// Event is streamed while a turn runs. Exactly one field is set.
type Event struct {
	Session string
	Text    string
	Tool    *Tool
}

// Tool is tool activity; State is "start" or "done".
type Tool struct {
	Name  string
	State string
}

// Result is a finished turn.
type Result struct {
	Session string
	Text    string
	// Final is the text written after the reply's last tool call, when
	// there was text before it too: the answer without the running
	// commentary. Empty when the whole text is the answer.
	Final string
	Usage json.RawMessage
}

// Provider is one agent CLI.
type Provider interface {
	Name() string
	Detect(ctx context.Context) protocol.ProviderStatus
	Run(ctx context.Context, req Request, emit func(Event)) (Result, error)
}

// lookPath finds a CLI on PATH or in the usual per-user install directories,
// which launchd's minimal PATH leaves out.
func lookPath(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{filepath.Join(home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".npm-global", "bin")} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

// command builds a CLI process in its own process group, so cancelling a
// turn also stops anything the CLI started.
func command(ctx context.Context, bin string, args []string, dir string, env []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// tailBuffer keeps the last n bytes written, for error messages from stderr.
type tailBuffer struct {
	n   int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.n {
		t.buf = t.buf[len(t.buf)-t.n:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return strings.TrimSpace(string(t.buf)) }

// runOutput runs a short command and returns its stdout.
func runOutput(ctx context.Context, timeout time.Duration, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	return string(out), err
}

// runStreaming starts a CLI, feeds its stdout to parse, and turns the outcome
// into a Result or a useful error (stderr tail when the stream had no result).
func runStreaming(ctx context.Context, bin string, args []string, req Request, name string, parse func(io.Reader) (*Result, error)) (Result, error) {
	cmd := command(ctx, bin, args, req.Dir, req.Env)
	stderr := &tailBuffer{n: 4096}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	res, parseErr := parse(stdout)
	// Drain so the process never blocks on a full pipe after the result.
	io.Copy(io.Discard, stdout)
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return Result{}, ErrCancelled
	}
	if parseErr != nil {
		return Result{}, parseErr
	}
	if res == nil {
		msg := stderr.String()
		if msg == "" && waitErr != nil {
			msg = waitErr.Error()
		}
		return Result{}, fmt.Errorf("%s exited without a result: %s", name, msg)
	}
	return *res, nil
}
