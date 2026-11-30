package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// Claude runs Claude Code in print mode with stream-json output.
type Claude struct {
	// ExtraArgs are appended to every run (for example an MCP config).
	ExtraArgs []string
}

// claudeTools is what a Claude agent may use: files, web search and fetch.
// There is no shell, per the design.
const claudeTools = "Read,Write,Edit,MultiEdit,Glob,Grep,WebSearch,WebFetch"

func claudeAllowed(req Request) string {
	tools := claudeTools
	for _, s := range mcpServers(req) {
		tools += ",mcp__" + s.Name
	}
	return tools
}

// claudeMCPArgs passes the turn's MCP servers (browser, bot) as this run's
// only ones, so the owner's own Claude MCP setup does not leak into agents.
func claudeMCPArgs(req Request) []string {
	servers := map[string]any{}
	for _, s := range mcpServers(req) {
		servers[s.Name] = map[string]any{"command": s.Server.Command, "args": s.Server.Args}
	}
	if len(servers) == 0 {
		return nil
	}
	cfg, _ := json.Marshal(map[string]any{"mcpServers": servers})
	return []string{"--mcp-config", string(cfg), "--strict-mcp-config"}
}

// Name implements Provider.
func (Claude) Name() string { return "claude" }

// Detect implements Provider.
func (Claude) Detect(ctx context.Context) protocol.ProviderStatus {
	st := protocol.ProviderStatus{Name: "claude", Models: []protocol.Model{}}
	bin, err := lookPath("claude")
	if err != nil {
		return st
	}
	st.Installed = true
	if out, err := runOutput(ctx, 10*time.Second, bin, "--version"); err == nil {
		st.Version = strings.Fields(out + " ")[0]
	}
	out, err := runOutput(ctx, 15*time.Second, bin, "auth", "status")
	var auth struct {
		LoggedIn bool `json:"loggedIn"`
	}
	if err == nil && json.Unmarshal([]byte(out), &auth) == nil {
		st.LoggedIn = auth.LoggedIn
	}
	if !st.LoggedIn {
		st.Error = "not signed in; run `claude` on this computer and sign in"
	}
	// Claude Code resolves these aliases to the newest model of each family.
	st.Models = []protocol.Model{
		{ID: "sonnet", Label: "Sonnet (latest)"},
		{ID: "opus", Label: "Opus (latest)"},
		{ID: "haiku", Label: "Haiku (latest)"},
	}
	return st
}

type claudeLine struct {
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	SessionID string          `json:"session_id"`
	IsError   bool            `json:"is_error"`
	Result    string          `json:"result"`
	Usage     json.RawMessage `json:"usage"`
	Event     *struct {
		Type  string `json:"type"`
		Delta *struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
		ContentBlock *struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"content_block"`
	} `json:"event"`
}

// Run implements Provider.
func (c Claude) Run(ctx context.Context, req Request, emit func(Event)) (Result, error) {
	bin, err := lookPath("claude")
	if err != nil {
		return Result{}, errors.New("claude is not installed on this computer")
	}
	args := []string{"-p", req.Prompt,
		"--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--permission-mode", "acceptEdits",
		"--allowedTools", claudeAllowed(req), "--disallowedTools", "Bash",
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--effort", req.Effort)
	}
	if req.Session != "" {
		args = append(args, "--resume", req.Session)
	}
	for _, d := range append(append([]string{}, req.ExtraDirs...), req.WritableDirs...) {
		args = append(args, "--add-dir", d)
	}
	args = append(args, claudeMCPArgs(req)...)
	args = append(args, c.ExtraArgs...)
	return runStreaming(ctx, bin, args, req, "claude", func(r io.Reader) (*Result, error) {
		return parseClaudeStream(r, emit)
	})
}

func parseClaudeStream(r io.Reader, emit func(Event)) (*Result, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	sessionSent := false
	tool := ""
	for sc.Scan() {
		var line claudeLine
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		switch line.Type {
		case "system":
			if line.Subtype == "init" && line.SessionID != "" && !sessionSent {
				sessionSent = true
				emit(Event{Session: line.SessionID})
			}
		case "stream_event":
			ev := line.Event
			if ev == nil {
				continue
			}
			switch {
			case ev.Type == "content_block_delta" && ev.Delta != nil && ev.Delta.Type == "text_delta" && ev.Delta.Text != "":
				emit(Event{Text: ev.Delta.Text})
			case ev.Type == "content_block_start" && ev.ContentBlock != nil && ev.ContentBlock.Type == "tool_use":
				tool = ev.ContentBlock.Name
				emit(Event{Tool: &Tool{Name: tool, State: "start"}})
			}
		case "user":
			// A user line carries tool results: the last tool finished.
			if tool != "" {
				emit(Event{Tool: &Tool{Name: tool, State: "done"}})
				tool = ""
			}
		case "result":
			if line.IsError || line.Subtype != "success" {
				msg := strings.TrimSpace(line.Result)
				if msg == "" {
					msg = line.Subtype
				}
				return nil, errors.New("claude: " + msg)
			}
			return &Result{Session: line.SessionID, Text: line.Result, Usage: line.Usage}, nil
		}
	}
	return nil, sc.Err()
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
