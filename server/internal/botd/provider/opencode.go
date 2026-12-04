package provider

import (
	"bufio"
	"cmp"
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
// and writes only inside the room folder, the turn's own MCP servers, and
// OpenCode's own automations off. The owner's own OpenCode config still loads
// underneath it for providers and models, but its MCP servers are blocked by
// policy and the agent sees only the tools on its allowlist (plus OpenCode's
// worktree_remove, which is gated by the edit rules and cannot be hidden).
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

// openCodeAllowed are the tools an agent keeps: files and the web. Every
// other tool (shell, subagents, skills, image and video generation,
// OpenCode's own session and worktree tools, the owner's MCP servers) is
// denied by a "*" rule before them, so tools OpenCode adds later stay off too.
// external_directory lets it read the wiki and memory copies outside the
// room folder; writes there are still governed by the edit rules.
var openCodeAllowed = []string{"read", "glob", "grep", "list", "edit", "webfetch", "websearch", "external_directory"}

// openCodeConfig is the per-run config. Edit resources are paths relative to
// the room folder, so denying "../*" and "/*" keeps writes inside it. The
// writable directories (the agent's memory) are allowed after the denials,
// both relative to the room folder and absolute, since the last matching
// rule wins.
//
// Two layers keep the agent to the turn's own MCP servers. The "mcp.use"
// policies stop every other server (such as the owner's own) from even
// connecting, which also keeps their tools out of the prompt. The agent's
// permissions deny every tool but openCodeAllowed and the turn's servers'
// tools (OpenCode names an MCP tool "<server>_<tool>"), plus execute, the
// code-mode tool that calls MCP tools, when the turn has servers.
func openCodeConfig(req Request) string {
	dir, writable := req.Dir, req.WritableDirs
	servers := map[string]any{}
	policies := []openCodeRule{{Action: "mcp.use", Resource: "*", Effect: "deny"}}
	rules := []openCodeRule{{Action: "*", Resource: "*", Effect: "deny"}}
	for _, a := range openCodeAllowed {
		rules = append(rules, openCodeRule{Action: a, Resource: "*", Effect: "allow"})
	}
	// Keep OpenCode's default for env files, which the read allow above
	// overrides: ask, which a run without anyone to ask refuses.
	rules = append(rules,
		openCodeRule{Action: "read", Resource: "*.env", Effect: "ask"},
		openCodeRule{Action: "read", Resource: "*.env.*", Effect: "ask"},
		openCodeRule{Action: "read", Resource: "*.env.example", Effect: "allow"},
	)
	for _, s := range mcpServers(req) {
		servers[s.Name] = map[string]any{"type": "local", "command": append([]string{s.Server.Command}, s.Server.Args...)}
		policies = append(policies, openCodeRule{Action: "mcp.use", Resource: s.Name, Effect: "allow"})
		rules = append(rules, openCodeRule{Action: s.Name + "_*", Resource: "*", Effect: "allow"})
	}
	if len(servers) > 0 {
		rules = append(rules, openCodeRule{Action: "execute", Resource: "*", Effect: "allow"})
	}
	rules = append(rules,
		openCodeRule{Action: "shell", Resource: "*", Effect: "deny"},
		openCodeRule{Action: "edit", Resource: "../*", Effect: "deny"},
		openCodeRule{Action: "edit", Resource: "/*", Effect: "deny"},
	)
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
		"policies":    policies,
		"agents": map[string]any{abbotAgent: map[string]any{
			"mode":        "primary",
			"permissions": rules,
		}},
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
	return runOpenCodeTurn(req, emit, func(req Request) (openCodeTurn, error) {
		var turn openCodeTurn
		_, err := runStreaming(ctx, bin, openCodeArgs(req), req, "opencode", func(r io.Reader) (*Result, error) {
			t, err := readOpenCodeStream(r, emit)
			if err != nil || t == nil {
				return nil, err
			}
			turn = *t
			return &Result{}, nil
		})
		return turn, err
	})
}

// openCodePatchRetry is sent when a reply printed a patch instead of
// applying it.
const openCodePatchRetry = "Your last reply printed an apply_patch block (*** Begin Patch ... *** End Patch) as text instead of calling your patch tool, so no file was changed. Apply that change now with your patch tool, then give your real reply to the previous message, without the patch text."

// runOpenCodeTurn runs a turn and, once, resumes its session when the
// reply printed a patch instead of applying it (GPT models sometimes write
// the apply_patch envelope as reply text). The retry's reply is posted when
// it called a file tool, so its text says what happened; otherwise (it
// failed, said nothing, or the patch was meant to be shown) the first reply
// is. Usage covers every run made.
func runOpenCodeTurn(req Request, emit func(Event), run func(Request) (openCodeTurn, error)) (Result, error) {
	first, err := run(req)
	if err != nil {
		return Result{}, err
	}
	if !printedPatch(first.text, first.edited) {
		return first.result(), nil
	}
	retry := req
	retry.Session, retry.Prompt = first.session, openCodePatchRetry
	emit(Event{Text: "\n\n"})
	second, err := run(retry)
	if errors.Is(err, ErrCancelled) {
		return Result{}, err
	}
	if err != nil {
		return first.result(), nil
	}
	out := first
	out.usage = first.usage.add(second.usage)
	if second.fileTool && strings.TrimSpace(second.text) != "" {
		out.text, out.final = second.text, second.final
	}
	return out.result(), nil
}

// openCodeFileTools are the tools that write files.
var openCodeFileTools = map[string]bool{"patch": true, "edit": true, "write": true}

// printedPatch reports whether a reply holds an apply_patch envelope (a
// "*** Begin Patch" line, a file header line, then "*** End Patch") although
// the turn changed no file.
func printedPatch(text string, edited bool) bool {
	if edited {
		return false
	}
	stage := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "*** Begin Patch":
			stage = 1
		case stage == 1 && (strings.HasPrefix(line, "*** Add File:") || strings.HasPrefix(line, "*** Update File:") || strings.HasPrefix(line, "*** Delete File:")):
			stage = 2
		case stage == 2 && line == "*** End Patch":
			return true
		}
	}
	return false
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
		Type  string `json:"type"`
		Text  string `json:"text"`
		Tool  string `json:"tool"`
		State *struct {
			Status string `json:"status"`
		} `json:"state"`
		Cost   float64         `json:"cost"`
		Tokens *openCodeTokens `json:"tokens"`
	} `json:"part"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// openCodeUsage is a reply's usage summed over its steps, under the names
// the server reads (input excludes cache reads). Context is not summed: it
// is what the last model call was sent (input plus cache reads and writes),
// the size of the session's context now, which the context limit checks.
type openCodeUsage struct {
	Input      int     `json:"input_tokens"`
	Output     int     `json:"output_tokens"`
	CacheRead  int     `json:"cache_read_tokens"`
	CacheWrite int     `json:"cache_creation_input_tokens"`
	Thinking   int     `json:"thinking_tokens"`
	Context    int     `json:"context_tokens,omitempty"`
	Cost       float64 `json:"cost,omitempty"`
}

func (u openCodeUsage) add(v openCodeUsage) openCodeUsage {
	return openCodeUsage{
		Input: u.Input + v.Input, Output: u.Output + v.Output,
		CacheRead: u.CacheRead + v.CacheRead, CacheWrite: u.CacheWrite + v.CacheWrite,
		Thinking: u.Thinking + v.Thinking, Cost: u.Cost + v.Cost,
		Context: cmp.Or(v.Context, u.Context), // the later run's last call
	}
}

// openCodeTurn is one finished run. fileTool is whether it called a file
// tool at all, edited whether one of those calls succeeded.
type openCodeTurn struct {
	session  string
	text     string
	final    string
	usage    openCodeUsage
	fileTool bool
	edited   bool
}

func (t openCodeTurn) result() Result {
	raw, _ := json.Marshal(t.usage)
	return Result{Session: t.session, Text: t.text, Final: t.final, Usage: raw}
}

// parseOpenCodeStream reads the JSON events into a Result.
func parseOpenCodeStream(r io.Reader, emit func(Event)) (*Result, error) {
	t, err := readOpenCodeStream(r, emit)
	if err != nil || t == nil {
		return nil, err
	}
	res := t.result()
	return &res, nil
}

// readOpenCodeStream reads the JSON events. OpenCode sends whole text
// parts and finished tool calls, one step at a time, and no final result
// line: the reply ends when the stream does.
func readOpenCodeStream(r io.Reader, emit func(Event)) (*openCodeTurn, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	var turn openCodeTurn
	var texts []string
	afterTool := -1 // index in texts of the first part after the last tool call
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
		if line.SessionID != "" && turn.session == "" {
			turn.session = line.SessionID
			emit(Event{Session: turn.session})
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
			afterTool = len(texts)
			if line.Part.Tool != "" {
				emit(Event{Tool: &Tool{Name: line.Part.Tool, State: "start"}})
				emit(Event{Tool: &Tool{Name: line.Part.Tool, State: "done"}})
			}
			if openCodeFileTools[line.Part.Tool] {
				turn.fileTool = true
				if line.Part.State != nil && line.Part.State.Status == "completed" {
					turn.edited = true
				}
			}
		case "step_finish":
			steps++
			turn.usage.Cost += line.Part.Cost
			if t := line.Part.Tokens; t != nil {
				turn.usage.Input += t.Input
				turn.usage.Output += t.Output
				turn.usage.Thinking += t.Reasoning
				turn.usage.CacheRead += t.Cache.Read
				turn.usage.CacheWrite += t.Cache.Write
				if sent := t.Input + t.Cache.Read + t.Cache.Write; sent > 0 {
					turn.usage.Context = sent
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if turn.session == "" || steps == 0 {
		return nil, nil
	}
	turn.text = strings.Join(texts, "\n\n")
	if afterTool > 0 && afterTool < len(texts) {
		turn.final = strings.Join(texts[afterTool:], "\n\n")
	}
	return &turn, nil
}
