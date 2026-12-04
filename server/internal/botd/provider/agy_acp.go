package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sunset-valley/abbot/server/internal/version"
)

// This file runs one agy turn over the Agent Client Protocol: botd starts
// `agy acp --agent abbot`, opens or resumes the session, sends the prompt and
// answers agy's permission requests, then closes stdin so agy exits as an
// editor would. Messages are newline-delimited JSON-RPC 2.0 on stdin and
// stdout.

// acpSetupTimeout bounds each call before the prompt (initialize, session
// setup, settings).
const acpSetupTimeout = 2 * time.Minute

// acpCancelGrace is how long a cancelled prompt may take to stop before
// agy is killed.
const acpCancelGrace = 10 * time.Second

// acpExitGrace is how long agy may take to exit after stdin closes, so it
// can save the conversation.
const acpExitGrace = 10 * time.Second

// acpCommandsWait is how long botd waits after setting up the session for
// agy's list of slash commands, which shows which agent the session runs.
const acpCommandsWait = 15 * time.Second

// agyDefaultCommands are slash commands only agy's default agent offers (a
// custom agent gets schedule, plan, grill-me and learn). agy falls back to
// that agent, with every tool, when it cannot load botd's agent definition,
// and says so only in its log.
var agyDefaultCommands = []string{"goal", "compact", "browser"}

// acpMessage is any JSON-RPC message.
type acpMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *acpError       `json:"error,omitempty"`
}

// acpError is a JSON-RPC error.
type acpError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *acpError) Error() string {
	msg := e.Message
	if len(e.Data) > 0 && string(e.Data) != "null" {
		var s string
		if json.Unmarshal(e.Data, &s) != nil {
			s = string(e.Data)
		}
		if s != "" && !strings.Contains(msg, s) {
			msg += ": " + s
		}
	}
	return msg
}

// acpConn is one JSON-RPC connection. Requests from agy are answered by
// onRequest and notifications go to onNotify, both on the read goroutine in
// arrival order.
type acpConn struct {
	w   io.Writer
	wmu sync.Mutex

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan acpMessage
	closed  error // set when the stream ends

	onNotify  func(method string, params json.RawMessage)
	onRequest func(method string, params json.RawMessage) (any, *acpError)
	done      chan struct{}
}

func newACPConn(w io.Writer) *acpConn {
	return &acpConn{w: w, pending: map[int64]chan acpMessage{}, done: make(chan struct{})}
}

func (c *acpConn) write(m acpMessage) error {
	m.JSONRPC = "2.0"
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = c.w.Write(append(data, '\n'))
	return err
}

// readLoop reads messages until r ends, then fails every pending call.
func (c *acpConn) readLoop(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 64<<20)
	for sc.Scan() {
		var m acpMessage
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch {
		case m.Method != "" && len(m.ID) > 0:
			var res any
			var rpcErr *acpError
			if c.onRequest != nil {
				res, rpcErr = c.onRequest(m.Method, m.Params)
			} else {
				rpcErr = &acpError{Code: -32601, Message: "method not found"}
			}
			reply := acpMessage{ID: m.ID, Error: rpcErr}
			if rpcErr == nil {
				reply.Result, _ = json.Marshal(res)
			}
			c.write(reply)
		case m.Method != "":
			if c.onNotify != nil {
				c.onNotify(m.Method, m.Params)
			}
		default:
			var id int64
			if json.Unmarshal(m.ID, &id) != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[id]
			delete(c.pending, id)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
	}
	err := sc.Err()
	if err == nil {
		err = io.EOF
	}
	c.mu.Lock()
	c.closed = err
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	close(c.done)
}

// call sends a request and decodes its result into out (which may be nil).
func (c *acpConn) call(ctx context.Context, method string, params, out any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ch := make(chan acpMessage, 1)
	c.mu.Lock()
	if c.closed != nil {
		c.mu.Unlock()
		return errACPClosed
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.mu.Unlock()
	idRaw, _ := json.Marshal(id)
	if err := c.write(acpMessage{ID: idRaw, Method: method, Params: raw}); err != nil {
		return err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return errACPClosed
		}
		if m.Error != nil {
			return m.Error
		}
		if out != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

func (c *acpConn) notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.write(acpMessage{Method: method, Params: raw})
}

var errACPClosed = errors.New("agy acp exited")

type acpSessionParams struct {
	SessionID             string     `json:"sessionId,omitempty"`
	Cwd                   string     `json:"cwd"`
	MCPServers            []struct{} `json:"mcpServers"`
	AdditionalDirectories []string   `json:"additionalDirectories,omitempty"`
}

// acpToolCall is the part of a tool_call, tool_call_update or permission
// request botd reads. agy sets name to its tool's name (write_file,
// run_command, ...) and locations to the files a file tool touches.
type acpToolCall struct {
	ToolCallID string `json:"toolCallId"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Locations  []struct {
		Path string `json:"path"`
	} `json:"locations"`
	Args struct {
		Path       string `json:"Path"`
		TargetFile string `json:"TargetFile"`
	} `json:"args"`
}

type acpUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	// Content is one block in a message chunk but a list (diffs, output) in
	// a tool call update, so it is decoded only for message chunks.
	Content json.RawMessage `json:"content"`
	acpToolCall
	Used              int `json:"used"` // usage_update: context tokens in use
	AvailableCommands []struct {
		Name string `json:"name"`
	} `json:"availableCommands"`
}

// acpTurn is the state of one turn while agy streams it.
type acpTurn struct {
	emit func(Event)
	// writable are the directories file tools may write in: the room
	// folder and the agent's memory.
	writable []string

	mu        sync.Mutex
	live      bool // false while session/load replays the history
	text      strings.Builder
	afterTool int // text length when the last tool call started; -1 before any
	tools     map[string]*acpToolState
	used      int
	commands  []string
	gotCmds   chan struct{} // closed at the first list of slash commands
}

type acpToolState struct {
	tool  string   // agy's tool name, such as write_file
	title string   // agy's description, shown only when nothing else names the tool
	paths []string // files the tool touches

	started, done bool
}

// label is the name shown in the room: agy's tool name, else its title.
func (t *acpTurn) label(st *acpToolState) string {
	if st.tool != "" {
		return st.tool
	}
	return st.title
}

// allowed reports whether botd lets this tool run when agy asks: reading and
// web search, and writes inside the room folder or the agent's memory.
// Anything else (commands, subagents, MCP tools) is refused, which matters if agy ever runs its default agent. The
// decision uses agy's tool names and file locations, never the title, which
// can quote anything.
func (t *acpTurn) allowed(st *acpToolState) bool {
	switch st.tool {
	case "read_file", "search_web":
		return true
	case "write_file", "edit_file":
		if len(st.paths) == 0 {
			return false
		}
		for _, p := range st.paths {
			if !insideAny(p, t.writable) {
				return false
			}
		}
		return true
	}
	return false
}

// insideAny reports whether the absolute path p is inside one of dirs,
// comparing both as written and with symlinks resolved (macOS's /tmp is
// /private/tmp).
func insideAny(p string, dirs []string) bool {
	if !filepath.IsAbs(p) {
		return false
	}
	paths := []string{filepath.Clean(p), resolveExisting(p)}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		roots := []string{filepath.Clean(d)}
		if r, err := filepath.EvalSymlinks(d); err == nil {
			roots = append(roots, r)
		}
		for _, root := range roots {
			for _, path := range paths {
				if rel, err := filepath.Rel(root, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					return true
				}
			}
		}
	}
	return false
}

// resolveExisting resolves symlinks in the longest existing prefix of p, for
// a file that may not exist yet.
func resolveExisting(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for dir := p; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(dir); err == nil {
			if r, err := filepath.EvalSymlinks(dir); err == nil {
				return filepath.Join(r, rest)
			}
			return p
		}
		if filepath.Dir(dir) == dir {
			return p
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

func (t *acpTurn) tool(c acpToolCall) *acpToolState {
	st := t.tools[c.ToolCallID]
	if st == nil {
		st = &acpToolState{}
		t.tools[c.ToolCallID] = st
	}
	if c.Name != "" {
		st.tool = c.Name
	}
	if c.Title != "" {
		st.title = c.Title
	}
	var paths []string
	for _, l := range c.Locations {
		if l.Path != "" {
			paths = append(paths, l.Path)
		}
	}
	for _, p := range []string{c.Args.Path, c.Args.TargetFile} {
		if p != "" && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	if len(paths) > 0 {
		st.paths = paths
	}
	return st
}

// onUpdate handles a session/update notification.
func (t *acpTurn) onUpdate(params json.RawMessage) {
	var p struct {
		Update acpUpdate `json:"update"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	u := p.Update
	t.mu.Lock()
	defer t.mu.Unlock()
	if u.SessionUpdate == "available_commands_update" {
		t.commands = t.commands[:0]
		for _, c := range u.AvailableCommands {
			t.commands = append(t.commands, c.Name)
		}
		select {
		case <-t.gotCmds:
		default:
			close(t.gotCmds)
		}
		return
	}
	if !t.live {
		return // history replayed by session/load
	}
	switch u.SessionUpdate {
	case "agent_message_chunk":
		var c struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		json.Unmarshal(u.Content, &c)
		if c.Type == "text" && c.Text != "" {
			// Text after a tool call starts a new paragraph, as OpenCode's
			// separate text parts do.
			if t.afterTool >= 0 && t.afterTool == t.text.Len() && t.text.Len() > 0 {
				t.text.WriteString("\n\n")
				t.emit(Event{Text: "\n\n"})
				t.afterTool = t.text.Len()
			}
			t.text.WriteString(c.Text)
			t.emit(Event{Text: c.Text})
		}
	case "tool_call", "tool_call_update":
		if u.ToolCallID == "" {
			return
		}
		st := t.tool(u.acpToolCall)
		if !st.started && (u.SessionUpdate == "tool_call" || u.Status != "") {
			st.started = true
			t.afterTool = t.text.Len()
			t.emit(Event{Tool: &Tool{Name: t.label(st), State: "start"}})
		}
		if !st.done && (u.Status == "completed" || u.Status == "failed") {
			st.done = true
			t.emit(Event{Tool: &Tool{Name: t.label(st), State: "done"}})
		}
	case "usage_update":
		if u.Used > 0 {
			t.used = u.Used
		}
	}
}

// defaultAgent reports whether the slash commands agy listed are its default
// agent's, which means it did not load botd's agent.
func (t *acpTurn) defaultAgent() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, c := range t.commands {
		if slices.Contains(agyDefaultCommands, c) {
			return true
		}
	}
	return false
}

// final is the text after the last tool call when there was text before it
// too, as OpenCode's Final.
func (t *acpTurn) final() string {
	s := t.text.String()
	if t.afterTool <= 0 || t.afterTool >= len(s) {
		return ""
	}
	return strings.TrimSpace(s[t.afterTool:])
}

// acpPermissionOption is one choice in session/request_permission.
type acpPermissionOption struct {
	OptionID string `json:"optionId"`
	Kind     string `json:"kind"`
}

// onPermission answers session/request_permission, allowing once (an
// "always" answer could be saved in agy's settings) or rejecting.
func (t *acpTurn) onPermission(params json.RawMessage) any {
	var p struct {
		ToolCall acpToolCall           `json:"toolCall"`
		Options  []acpPermissionOption `json:"options"`
	}
	json.Unmarshal(params, &p)
	t.mu.Lock()
	allow := t.allowed(t.tool(p.ToolCall))
	t.mu.Unlock()
	kinds := []string{"reject_once", "reject_always"}
	if allow {
		kinds = []string{"allow_once"}
	}
	for _, k := range kinds {
		for _, o := range p.Options {
			if o.Kind == k {
				return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": o.OptionID}}
			}
		}
	}
	return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}
}

// acpUsage maps ACP's usage to the keys the server reads (see the opencode
// provider). agy's inputTokens excludes cache reads, and its outputTokens
// includes the thinking tokens.
func acpUsage(raw json.RawMessage, used int) json.RawMessage {
	var u struct {
		Input      int `json:"inputTokens"`
		Output     int `json:"outputTokens"`
		CacheRead  int `json:"cachedReadTokens"`
		CacheWrite int `json:"cachedWriteTokens"`
		Thought    int `json:"thoughtTokens"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &u) == nil && (u.Input > 0 || u.Output > 0) {
		out, _ := json.Marshal(openCodeUsage{
			Input:      u.Input,
			Output:     max(0, u.Output-u.Thought),
			CacheRead:  u.CacheRead,
			CacheWrite: u.CacheWrite,
			Thinking:   u.Thought,
			Context:    used,
		})
		return out
	}
	if used > 0 {
		out, _ := json.Marshal(openCodeUsage{Input: used, Context: used})
		return out
	}
	return nil
}

// acpEffort maps botd's effort to agy's thinking levels.
func acpEffort(effort string) string {
	if effort == "max" {
		return "xhigh"
	}
	return effort
}

// runAgyACP runs one turn over `agy acp`. agentDir holds the agent
// definition (see writeAgyAgent).
func runAgyACP(ctx context.Context, bin, agentDir string, req Request, emit func(Event)) (Result, error) {
	// The process outlives ctx briefly: a cancelled turn is first asked to
	// stop over the protocol, and agy gets time to save the conversation.
	procCtx, kill := context.WithCancel(context.Background())
	defer kill()
	cmd := command(procCtx, bin, []string{"acp", "--disable-telemetry", "--agent", agyAgent}, req.Dir, req.Env)
	stderr := &tailBuffer{n: 4096}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Result{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	turn := &acpTurn{
		emit:      emit,
		writable:  append([]string{req.Dir}, req.WritableDirs...),
		afterTool: -1,
		tools:     map[string]*acpToolState{},
		gotCmds:   make(chan struct{}),
	}
	conn := newACPConn(stdin)
	conn.onNotify = func(method string, params json.RawMessage) {
		if method == "session/update" {
			turn.onUpdate(params)
		}
	}
	conn.onRequest = func(method string, params json.RawMessage) (any, *acpError) {
		if method == "session/request_permission" {
			return turn.onPermission(params), nil
		}
		// No questions, files or terminals: botd declares none of them.
		return nil, &acpError{Code: -32601, Message: "botd does not support " + method}
	}
	go conn.readLoop(stdout)

	finish := func() error {
		stdin.Close()
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		select {
		case err := <-exited:
			return err
		case <-time.After(acpExitGrace):
			kill()
			return <-exited
		}
	}
	fail := func(err error) (Result, error) {
		finish()
		if ctx.Err() != nil {
			return Result{}, ErrCancelled
		}
		if errors.Is(err, errACPClosed) {
			if msg := stderr.String(); msg != "" {
				return Result{}, fmt.Errorf("agy acp exited: %s", msg)
			}
		}
		msg := err.Error()
		if strings.Contains(msg, "uthentication") || strings.Contains(msg, "not logged in") {
			msg += "; sign in again by running `agy` on this computer"
		}
		return Result{}, errors.New("agy: " + msg)
	}
	setup := func(method string, params, out any) error {
		c, cancel := context.WithTimeout(ctx, acpSetupTimeout)
		defer cancel()
		return conn.call(c, method, params, out)
	}

	err = setup("initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false},
		"clientInfo":         map[string]string{"name": "botd", "version": version.Version},
	}, nil)
	if err != nil {
		return fail(err)
	}

	dirs := append(append(append([]string{}, req.ExtraDirs...), req.WritableDirs...), agentDir)
	// No MCP servers: agy would not give them to botd's agent (see Agy).
	sp := acpSessionParams{Cwd: req.Dir, MCPServers: []struct{}{}, AdditionalDirectories: dirs}
	sessionID := req.Session
	if sessionID == "" {
		var res struct {
			SessionID string `json:"sessionId"`
		}
		if err := setup("session/new", sp, &res); err != nil {
			return fail(err)
		}
		if res.SessionID == "" {
			return fail(errors.New("session/new returned no session"))
		}
		sessionID = res.SessionID
	} else {
		sp.SessionID = sessionID
		// session/resume restores the session without replaying its
		// history; older agy versions only have session/load.
		err := setup("session/resume", sp, nil)
		var rpcErr *acpError
		if errors.As(err, &rpcErr) && rpcErr.Code == -32601 {
			err = setup("session/load", sp, nil)
		}
		if err != nil {
			return fail(err)
		}
	}
	turn.mu.Lock()
	turn.live = true
	turn.mu.Unlock()
	emit(Event{Session: sessionID})

	if req.Model != "" {
		if err := setup("session/set_model", map[string]string{"sessionId": sessionID, "modelId": req.Model}, nil); err != nil {
			return fail(fmt.Errorf("model %s: %w", req.Model, err))
		}
	}
	if req.Effort != "" {
		p := map[string]string{"sessionId": sessionID, "configId": "thought_level", "value": acpEffort(req.Effort)}
		// A level the model does not offer keeps the model's own; the turn
		// still runs.
		if err := setup("session/set_config_option", p, nil); err != nil && ctx.Err() != nil {
			return fail(err)
		}
	}
	select {
	case <-turn.gotCmds:
	case <-time.After(acpCommandsWait):
		return fail(errors.New("agy did not say which agent the session runs; check that agy is up to date"))
	case <-ctx.Done():
		return fail(ctx.Err())
	}
	if turn.defaultAgent() {
		return fail(errors.New("agy did not load botd's agent and would run its default agent with every tool; check that agy is up to date"))
	}

	type promptResult struct {
		StopReason string          `json:"stopReason"`
		Usage      json.RawMessage `json:"usage"`
	}
	type promptDone struct {
		res promptResult
		err error
	}
	doneCh := make(chan promptDone, 1)
	go func() {
		var r promptResult
		err := conn.call(context.Background(), "session/prompt", map[string]any{
			"sessionId": sessionID,
			"prompt":    []map[string]string{{"type": "text", "text": req.Prompt}},
		}, &r)
		doneCh <- promptDone{r, err}
	}()
	var pd promptDone
	select {
	case pd = <-doneCh:
	case <-ctx.Done():
		conn.notify("session/cancel", map[string]string{"sessionId": sessionID})
		select {
		case <-doneCh:
		case <-time.After(acpCancelGrace):
			syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		}
		finish()
		return Result{}, ErrCancelled
	}
	if pd.err != nil {
		return fail(pd.err)
	}
	finish()
	if pd.res.StopReason == "cancelled" {
		return Result{}, ErrCancelled
	}
	turn.mu.Lock()
	defer turn.mu.Unlock()
	// A refusal, or a turn that produced nothing (agy ends a turn at once,
	// with no usage, when it cannot build the agent), is a failure; agy's own
	// explanation (such as a Terms of Service suspension) is on stderr.
	if pd.res.StopReason == "refusal" || (turn.text.Len() == 0 && len(turn.tools) == 0) {
		msg := "agy refused to answer"
		if pd.res.StopReason != "refusal" {
			msg = "agy ended the turn without a reply (stop reason " + pd.res.StopReason + ")"
		}
		if tail := stderr.String(); tail != "" {
			msg += ": " + tail
		}
		return Result{}, errors.New(msg)
	}
	return Result{Session: sessionID, Text: turn.text.String(), Final: turn.final(), Usage: acpUsage(pd.res.Usage, turn.used)}, nil
}
