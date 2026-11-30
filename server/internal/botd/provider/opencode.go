package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// OpenCode runs the OpenCode CLI with `opencode run --format json`.
//
// Each run uses a private server (--standalone) so the per-run config in
// OPENCODE_CONFIG_CONTENT applies: an agent named abbotAgent with no shell
// and writes only inside the room folder, plus the browser MCP server, and
// OpenCode's own automations off. The owner's own OpenCode config (providers,
// models, other MCP servers) still loads underneath it.
type OpenCode struct{}

// abbotAgent is the OpenCode agent every run uses.
const abbotAgent = "abbot"

// Name implements Provider.
func (OpenCode) Name() string { return "opencode" }

// Detect implements Provider. OpenCode lists every model its configured
// providers offer (some need no sign-in), so having models is being
// signed in.
func (OpenCode) Detect(ctx context.Context) protocol.ProviderStatus {
	st := protocol.ProviderStatus{Name: "opencode", Models: []protocol.Model{}}
	bin, err := lookPath("opencode")
	if err != nil {
		return st
	}
	st.Installed = true
	if out, err := runOutput(ctx, 10*time.Second, bin, "--version"); err == nil {
		f := strings.Fields(out)
		if len(f) > 0 {
			st.Version = strings.TrimPrefix(f[len(f)-1], "v")
		}
	}
	if out, err := runOutput(ctx, 30*time.Second, bin, "models"); err == nil {
		st.Models = parseOpenCodeModels(out)
	}
	st.LoggedIn = len(st.Models) > 0
	if !st.LoggedIn {
		st.Error = "no models; run `opencode auth login` on this computer"
	}
	return st
}

// parseOpenCodeModels reads `opencode models`: one provider/model per line.
func parseOpenCodeModels(out string) []protocol.Model {
	models := []protocol.Model{}
	for _, line := range strings.Split(out, "\n") {
		id := strings.TrimSpace(line)
		if id == "" || !strings.Contains(id, "/") || strings.ContainsAny(id, " \t") {
			continue
		}
		models = append(models, protocol.Model{ID: id, Label: id})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models
}

type openCodeRule struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}

// openCodeConfig is the per-run config. Edit resources are paths relative to
// the room folder, so denying "../*" and "/*" keeps writes inside it. The
// writable directories (the agent's memory) are allowed after the denials,
// both relative to the room folder and absolute, since the last matching
// rule wins.
func openCodeConfig(req Request) string {
	dir, writable := req.Dir, req.WritableDirs
	rules := []openCodeRule{
		{Action: "shell", Resource: "*", Effect: "deny"},
		{Action: "edit", Resource: "../*", Effect: "deny"},
		{Action: "edit", Resource: "/*", Effect: "deny"},
	}
	for _, w := range writable {
		rules = append(rules, openCodeRule{Action: "edit", Resource: w + "/*", Effect: "allow"})
		if rel, err := filepath.Rel(dir, w); err == nil && dir != "" {
			rules = append(rules, openCodeRule{Action: "edit", Resource: filepath.ToSlash(rel) + "/*", Effect: "allow"})
		}
	}
	cfg := map[string]any{
		// OpenCode's automations wake the run's session, which lives in a
		// private server that exits with the run, so they never reach the
		// conversation (and could run shell commands). Agents schedule with
		// the bot's routine tools instead.
		"automations": false,
		"agents": map[string]any{abbotAgent: map[string]any{
			"mode":        "primary",
			"permissions": rules,
		}},
	}
	servers := map[string]any{}
	for _, s := range mcpServers(req) {
		servers[s.Name] = map[string]any{"type": "local", "command": append([]string{s.Server.Command}, s.Server.Args...)}
	}
	if len(servers) > 0 {
		cfg["mcp"] = map[string]any{"servers": servers}
	}
	out, _ := json.Marshal(cfg)
	return string(out)
}

func openCodeArgs(req Request) []string {
	args := []string{"run", "--standalone", "--format", "json", "--agent", abbotAgent}
	if req.Model != "" {
		m := req.Model
		if req.Effort != "" && !strings.Contains(m, "#") {
			m += "#" + req.Effort // OpenCode calls effort levels variants
		}
		args = append(args, "-m", m)
	}
	if req.Session != "" {
		args = append(args, "-s", req.Session)
	} else {
		// Keep bot sessions out of the owner's own session list.
		args = append(args, "--archived")
	}
	return append(args, "--", req.Prompt)
}

// Run implements Provider.
func (OpenCode) Run(ctx context.Context, req Request, emit func(Event)) (Result, error) {
	bin, err := lookPath("opencode")
	if err != nil {
		return Result{}, errors.New("opencode is not installed on this computer")
	}
	req.Env = append(append([]string{}, req.Env...),
		"OPENCODE_CONFIG_CONTENT="+openCodeConfig(req),
		"OPENCODE_DISABLE_AUTOUPDATE=1",
	)
	return runStreaming(ctx, bin, openCodeArgs(req), req, "opencode", func(r io.Reader) (*Result, error) {
		return parseOpenCodeStream(r, emit)
	})
}

type openCodeTokens struct {
	Input     int `json:"input"`
	Output    int `json:"output"`
	Reasoning int `json:"reasoning"`
	Cache     struct {
		Read  int `json:"read"`
		Write int `json:"write"`
	} `json:"cache"`
}

type openCodeLine struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
	Part      *struct {
		Type   string          `json:"type"`
		Text   string          `json:"text"`
		Tool   string          `json:"tool"`
		Cost   float64         `json:"cost"`
		Tokens *openCodeTokens `json:"tokens"`
	} `json:"part"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// openCodeUsage is a reply's usage summed over its steps, under the names
// the server reads (input excludes cache reads).
type openCodeUsage struct {
	Input      int     `json:"input_tokens"`
	Output     int     `json:"output_tokens"`
	CacheRead  int     `json:"cache_read_tokens"`
	CacheWrite int     `json:"cache_creation_input_tokens"`
	Thinking   int     `json:"thinking_tokens"`
	Cost       float64 `json:"cost,omitempty"`
}

// parseOpenCodeStream reads the JSON events. OpenCode sends whole text
// parts and finished tool calls, one step at a time, and no final result
// line: the reply ends when the stream does.
func parseOpenCodeStream(r io.Reader, emit func(Event)) (*Result, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	var session string
	var texts []string
	var usage openCodeUsage
	steps := 0
	for sc.Scan() {
		var line openCodeLine
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		if line.Type == "error" {
			msg := "turn failed"
			if line.Error != nil && line.Error.Message != "" {
				msg = line.Error.Message
			}
			if strings.Contains(strings.ToLower(msg), "api key") {
				msg += " (a provider key set as {env:NAME} in the OpenCode config must be in botd's environment, or stored with `opencode auth login`)"
			}
			return nil, errors.New("opencode: " + msg)
		}
		if line.SessionID != "" && session == "" {
			session = line.SessionID
			emit(Event{Session: session})
		}
		if line.Part == nil {
			continue
		}
		switch line.Type {
		case "text":
			if line.Part.Text == "" {
				continue
			}
			if len(texts) > 0 {
				emit(Event{Text: "\n\n"})
			}
			emit(Event{Text: line.Part.Text})
			texts = append(texts, line.Part.Text)
		case "tool_use":
			if line.Part.Tool != "" {
				emit(Event{Tool: &Tool{Name: line.Part.Tool, State: "start"}})
				emit(Event{Tool: &Tool{Name: line.Part.Tool, State: "done"}})
			}
		case "step_finish":
			steps++
			usage.Cost += line.Part.Cost
			if t := line.Part.Tokens; t != nil {
				usage.Input += t.Input
				usage.Output += t.Output
				usage.Thinking += t.Reasoning
				usage.CacheRead += t.Cache.Read
				usage.CacheWrite += t.Cache.Write
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if session == "" || steps == 0 {
		return nil, nil
	}
	raw, _ := json.Marshal(usage)
	return &Result{Session: session, Text: strings.Join(texts, "\n\n"), Usage: raw}, nil
}
