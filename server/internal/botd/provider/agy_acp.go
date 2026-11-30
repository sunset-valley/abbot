package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sunset-valley/abbot/server/internal/botd/browser"
	"github.com/sunset-valley/abbot/server/internal/version"
)

// This file runs one agy turn over the Agent Client Protocol: botd starts
// `agy acp`, opens or loads the session, sends the prompt and answers agy's
// permission requests, then closes stdin so agy exits as an editor would.
// Messages are newline-delimited JSON-RPC 2.0 on stdin and stdout.

// acpSetupTimeout bounds each call before the prompt (initialize, session
// setup, settings).
const acpSetupTimeout = 2 * time.Minute

// acpCancelGrace is how long a cancelled prompt may take to stop before
// agy is killed.
const acpCancelGrace = 10 * time.Second

// acpExitGrace is how long agy may take to exit after stdin closes, so it
// can save the conversation.
const acpExitGrace = 10 * time.Second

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

// acpMCPServer is a stdio MCP server in session/new and session/load.
type acpMCPServer struct {
	Name    string        `json:"name"`
	Command string        `json:"command"`
	Args    []string      `json:"args"`
	Env     []acpEnvEntry `json:"env"`
}

type acpEnvEntry struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type acpSessionParams struct {
	SessionID             string         `json:"sessionId,omitempty"`
	Cwd                   string         `json:"cwd"`
	MCPServers            []acpMCPServer `json:"mcpServers"`
	AdditionalDirectories []string       `json:"additionalDirectories,omitempty"`
}

// acpToolCall is the part of a tool_call, tool_call_update or permission
// request botd reads.
type acpToolCall struct {
	ToolCallID string `json:"toolCallId"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	RawInput   struct {
		ServerName string `json:"ServerName"`
		ToolName   string `json:"ToolName"`
	} `json:"rawInput"`
}

type acpUpdate struct {
	SessionUpdate string `json:"sessionUpdate"`
	Content       struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	acpToolCall
	Used int `json:"used"` // usage_update: context tokens in use
}

// acpTurn is the state of one turn while agy streams it.
type acpTurn struct {
	emit func(Event)

	mu    sync.Mutex
	live  bool // false while session/load replays the history
	text  strings.Builder
	tools map[string]*acpToolState
	used  int
}

type acpToolState struct {
	tool    string // agy's tool name, such as call_mcp_tool or read_url_content
	mcpTool string // for call_mcp_tool, the MCP server's tool
	server  string // for call_mcp_tool, the MCP server
	title   string // agy's description, shown only when nothing else names the tool

	started, done bool
}

// label is the name shown in the room.
func (st *acpToolState) label() string {
	switch {
	case st.mcpTool != "":
		return st.mcpTool
	case st.tool != "":
		return st.tool
	}
	return st.title
}

// allowed reports whether botd lets this tool run when agy asks. The
// decision uses only agy's tool names, never the title, which can quote
// anything (a shell command, a URL).
func (st *acpToolState) allowed() bool {
	switch st.tool {
	case "call_mcp_tool":
		return st.server == BrowserServer
	case agyWebTool:
		return true
	}
	return false
}

// agyWebTool is agy's web page reader, which print mode allowed with
// read_url(*).
const agyWebTool = "read_url_content"

func (t *acpTurn) tool(c acpToolCall) *acpToolState {
	st := t.tools[c.ToolCallID]
	if st == nil {
		st = &acpToolState{}
		t.tools[c.ToolCallID] = st
	}
	if c.Name != "" {
		st.tool = c.Name
	}
	if c.RawInput.ToolName != "" {
		st.mcpTool = c.RawInput.ToolName
	}
	if c.RawInput.ServerName != "" {
		st.server = c.RawInput.ServerName
	}
	if c.Title != "" {
		st.title = c.Title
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
	if !t.live {
		return // history replayed by session/load
	}
	switch u.SessionUpdate {
	case "agent_message_chunk":
		if u.Content.Type == "text" && u.Content.Text != "" {
			t.text.WriteString(u.Content.Text)
			t.emit(Event{Text: u.Content.Text})
		}
	case "tool_call", "tool_call_update":
		if u.ToolCallID == "" {
			return
		}
		st := t.tool(u.acpToolCall)
		if !st.started && (u.SessionUpdate == "tool_call" || u.Status != "") {
			st.started = true
			t.emit(Event{Tool: &Tool{Name: st.label(), State: "start"}})
		}
		if !st.done && (u.Status == "completed" || u.Status == "failed") {
			st.done = true
			t.emit(Event{Tool: &Tool{Name: st.label(), State: "done"}})
		}
	case "usage_update":
		if u.Used > 0 {
			t.used = u.Used
		}
	}
}

// acpPermissionOption is one choice in session/request_permission.
type acpPermissionOption struct {
	OptionID string `json:"optionId"`
	Kind     string `json:"kind"`
}

// onPermission answers session/request_permission. As in print mode, file
// edits are approved by the accept-edits mode without asking; of the tools
// that ask, only the browser MCP tools and web page reading are allowed, each
// once (an "always" answer could be saved in agy's settings).
func (t *acpTurn) onPermission(params json.RawMessage) any {
	var p struct {
		ToolCall acpToolCall           `json:"toolCall"`
		Options  []acpPermissionOption `json:"options"`
	}
	json.Unmarshal(params, &p)
	t.mu.Lock()
	allow := t.tool(p.ToolCall).allowed()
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

// acpUsage maps ACP's usage to the keys print mode reported, which the
// server's token accounting reads.
func acpUsage(raw json.RawMessage, used int) json.RawMessage {
	var u struct {
		Input     int `json:"inputTokens"`
		Output    int `json:"outputTokens"`
		CacheRead int `json:"cachedReadTokens"`
		Thought   int `json:"thoughtTokens"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &u) == nil && (u.Input > 0 || u.Output > 0) {
		out, _ := json.Marshal(map[string]int{
			"input_tokens":      u.Input,
			"output_tokens":     u.Output,
			"cache_read_tokens": u.CacheRead,
			"thinking_tokens":   u.Thought,
		})
		return out
	}
	if used > 0 {
		out, _ := json.Marshal(map[string]int{"input_tokens": used})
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

// runAgyACP runs one turn over `agy acp`.
func runAgyACP(ctx context.Context, bin string, req Request, emit func(Event)) (Result, error) {
	// The process outlives ctx briefly: a cancelled turn is first asked to
	// stop over the protocol, and agy gets time to save the conversation.
	procCtx, kill := context.WithCancel(context.Background())
	defer kill()
	cmd := command(procCtx, bin, []string{"acp"}, req.Dir, req.Env)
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
	conn := newACPConn(stdin)
	turn := &acpTurn{emit: emit, tools: map[string]*acpToolState{}}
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
		if strings.Contains(msg, "authentication") || strings.Contains(msg, "not logged in") {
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

	sp := acpSessionParams{Cwd: req.Dir, MCPServers: []acpMCPServer{}, AdditionalDirectories: req.ExtraDirs}
	// A browser registered in agy's global config already reaches this turn
	// through req.Env; adding a second server of the same name would clash.
	if req.Browser != nil && !browser.AgyRegistered() {
		s := acpMCPServer{Name: BrowserServer, Command: req.Browser.Command, Args: req.Browser.Args, Env: []acpEnvEntry{}}
		for _, kv := range req.Env {
			if k, v, ok := strings.Cut(kv, "="); ok {
				s.Env = append(s.Env, acpEnvEntry{Name: k, Value: v})
			}
		}
		sp.MCPServers = append(sp.MCPServers, s)
	}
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
		if err := setup("session/load", sp, nil); err != nil {
			return fail(err)
		}
	}
	turn.mu.Lock()
	turn.live = true
	turn.mu.Unlock()
	emit(Event{Session: sessionID})

	if err := setup("session/set_mode", map[string]string{"sessionId": sessionID, "modeId": "accept-edits"}, nil); err != nil {
		return fail(err)
	}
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
	// A refusal, or a turn that produced nothing, is a failure; agy's own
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
	return Result{Session: sessionID, Text: turn.text.String(), Usage: acpUsage(pd.res.Usage, turn.used)}, nil
}
