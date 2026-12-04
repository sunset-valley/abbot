package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// fakeAgyACP plays agy's side. Shapes follow what agy 1.5.21 sends.
func fakeAgyACP(scenario string) {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	out := json.NewEncoder(os.Stdout)
	nextID := 1000
	send := func(m map[string]any) { m["jsonrpc"] = "2.0"; out.Encode(m) }
	update := func(sid string, u map[string]any) {
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": sid, "update": u}})
	}
	text := func(sid, s string) {
		update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": s}})
	}
	commands := func(sid string, names ...string) {
		var list []map[string]string
		for _, n := range names {
			list = append(list, map[string]string{"name": n, "description": n})
		}
		update(sid, map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": list})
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
	var session []byte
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
			session, _ = json.Marshal(m.Params)
			reply(map[string]any{"sessionId": "sess-new"})
			switch scenario {
			case "default-agent":
				commands("sess-new", "goal", "compact", "schedule", "browser", "plan")
			case "no-commands":
			default:
				// What agy 1.5.22 lists for a custom agent.
				commands("sess-new", "schedule", "plan", "grill-me", "learn")
			}
		case "session/resume":
			if scenario == "load" {
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "unknown session/resume"}})
				continue
			}
			reply(map[string]any{})
			commands(sid, "schedule", "plan")
		case "session/load":
			// History is replayed before the answer.
			update(sid, map[string]any{"sessionUpdate": "user_message_chunk", "content": map[string]any{"type": "text", "text": "old question"}})
			text(sid, "old answer")
			update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "old", "name": "read_file", "status": "completed"})
			reply(nil)
			commands(sid, "schedule", "plan")
		case "session/set_model":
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
			opts := []map[string]any{{"optionId": "allow", "kind": "allow_once"}, {"optionId": "deny", "kind": "reject_once"}}
			perm := func(call map[string]any) string {
				return string(ask("session/request_permission", map[string]any{"sessionId": sid, "toolCall": call, "options": opts}))
			}
			var params map[string]string
			json.Unmarshal([]byte(os.Getenv("FAKE_AGY_PARAMS")), &params)
			switch scenario {
			case "turn":
				update(sid, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "thinking"}})
				text(sid, "Looking.")
				update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "name": "search_web", "title": "Search the web", "status": "in_progress", "kind": "fetch"})
				answers := map[string]string{
					"search":    perm(map[string]any{"toolCallId": "t1", "name": "search_web", "status": "pending"}),
					"bot":       perm(map[string]any{"toolCallId": "t2", "name": "mcp_abbot-bot_room_note"}),
					"othermcp":  perm(map[string]any{"toolCallId": "t3", "name": "mcp_figma_get_file"}),
					"shell":     perm(map[string]any{"toolCallId": "t4", "name": "run_command", "title": "rm -rf /"}),
					"title":     perm(map[string]any{"toolCallId": "t5", "title": "write_file " + params["dir"] + "/x"}),
					"write":     perm(map[string]any{"toolCallId": "t6", "name": "write_file", "kind": "edit", "args": map[string]any{"Path": params["dir"] + "/note.txt"}, "locations": []map[string]string{{"path": params["dir"] + "/note.txt"}}}),
					"memory":    perm(map[string]any{"toolCallId": "t7", "name": "edit_file", "locations": []map[string]string{{"path": params["memory"] + "/a/b.md"}}}),
					"outside":   perm(map[string]any{"toolCallId": "t8", "name": "write_file", "locations": []map[string]string{{"path": params["dir"] + "/../escape.txt"}}}),
					"nopath":    perm(map[string]any{"toolCallId": "t9", "name": "write_file"}),
					"read":      perm(map[string]any{"toolCallId": "t10", "name": "read_file", "locations": []map[string]string{{"path": "/etc/hosts"}}}),
					"question":  string(ask("elicitation/create", map[string]any{"message": "which?"})),
					"arguments": strings.Join(os.Args[1:], " "),
				}
				// A finished tool's content is a list, unlike a message chunk's.
				update(sid, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed",
					"content": []map[string]any{{"type": "content", "content": map[string]string{"type": "text", "text": "results"}}}})
				a, _ := json.Marshal(answers)
				text(sid, "answers="+string(a)+"\n")
				text(sid, "session="+string(session))
				reply(map[string]any{"stopReason": "end_turn", "usage": map[string]any{"inputTokens": 100, "outputTokens": 7, "cachedReadTokens": 40, "thoughtTokens": 3, "totalTokens": 147}})
			case "load", "resume":
				update(sid, map[string]any{"sessionUpdate": "usage_update", "used": 1234, "size": 100000})
				text(sid, "calls="+strings.Join(calls, ","))
				reply(map[string]any{"stopReason": "end_turn"})
			case "tos":
				send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32603, "message": "Internal error",
					"data": "transport error (PermissionDenied, HTTP 403): This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product."}})
			case "cancel":
				text(sid, "working")
				for in.Scan() {
					if strings.Contains(in.Text(), `"session/cancel"`) {
						reply(map[string]any{"stopReason": "cancelled"})
						break
					}
				}
			case "empty":
				// What agy does when the agent names a tool it does not know.
				reply(map[string]any{"stopReason": "end_turn"})
			case "empty-tos":
				fmt.Fprintln(os.Stderr, "run ended with error and no response: This service has been disabled in this account for violation of Terms of Service.")
				reply(map[string]any{"stopReason": "end_turn"})
			case "refusal":
				text(sid, "partial")
				reply(map[string]any{"stopReason": "refusal"})
			case "crash":
				fmt.Fprintln(os.Stderr, "panic: something broke")
				os.Exit(2)
			default:
				text(sid, "prompted")
				reply(map[string]any{"stopReason": "end_turn"})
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
	params, _ := json.Marshal(map[string]string{"dir": req.Dir, "memory": strings.Join(req.WritableDirs, "")})
	t.Setenv("FAKE_AGY_PARAMS", string(params))
	var events []Event
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := runAgyACP(ctx, os.Args[0], "/botd/agy", req, func(e Event) { events = append(events, e) })
	return res, events, err
}

func TestACPTurn(t *testing.T) {
	memory := t.TempDir()
	res, events, err := runFake(t, "turn", Request{Prompt: "hi", Model: "gemini-4-hydrogen-low", Effort: "max",
		ExtraDirs: []string{"/wiki"}, WritableDirs: []string{memory},
		Browser: &MCPServer{Command: "/bin/botd", Args: []string{"browser-mcp"}},
		Bot:     &MCPServer{Command: "/bin/botd", Args: []string{"bot-mcp"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Session != "sess-new" || events[0].Session != "sess-new" {
		t.Fatalf("session: %+v %+v", res.Session, events[0])
	}
	_, after, _ := strings.Cut(res.Text, "answers=")
	line, rest, _ := strings.Cut(after, "\n")
	var answers map[string]string
	if err := json.Unmarshal([]byte(line), &answers); err != nil {
		t.Fatalf("answers in %q: %v", res.Text, err)
	}
	allow, deny := `{"outcome":{"optionId":"allow","outcome":"selected"}}`, `{"outcome":{"optionId":"deny","outcome":"selected"}}`
	for k, want := range map[string]string{
		"search": allow, "write": allow, "memory": allow, "read": allow,
		"bot": deny, "othermcp": deny, "shell": deny, "title": deny, "outside": deny, "nopath": deny,
	} {
		if answers[k] != want {
			t.Errorf("%s: %s, want %s", k, answers[k], want)
		}
	}
	if !strings.Contains(answers["question"], `"code":-32601`) {
		t.Errorf("question: %s", answers["question"])
	}
	if answers["arguments"] != "acp --disable-telemetry --agent abbot" {
		t.Errorf("arguments: %q", answers["arguments"])
	}
	for _, want := range []string{
		`"additionalDirectories":["/wiki","` + memory + `","/botd/agy"]`,
		`"mcpServers":[]`,
	} {
		if !strings.Contains(rest, want) {
			t.Errorf("session params %s lack %s", rest, want)
		}
	}
	if !strings.HasPrefix(res.Text, "Looking.\n\nanswers=") || strings.Contains(res.Text, "thinking") {
		t.Errorf("text: %q", res.Text)
	}
	if !strings.HasPrefix(res.Final, "answers=") {
		t.Errorf("final: %q", res.Final)
	}
	var tools []string
	for _, e := range events {
		if e.Tool != nil {
			tools = append(tools, e.Tool.Name+":"+e.Tool.State)
		}
	}
	if strings.Join(tools, ",") != "search_web:start,search_web:done" {
		t.Errorf("tools: %v", tools)
	}
	var u map[string]int
	json.Unmarshal(res.Usage, &u)
	if u["input_tokens"] != 100 || u["output_tokens"] != 4 || u["cache_read_tokens"] != 40 || u["thinking_tokens"] != 3 {
		t.Errorf("usage: %s", res.Usage)
	}
}

func TestACPResume(t *testing.T) {
	res, _, err := runFake(t, "resume", Request{Prompt: "next", Session: "sess-old"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "calls=initialize,session/resume,session/prompt" || res.Session != "sess-old" {
		t.Errorf("result: %+v", res)
	}
	if string(res.Usage) != `{"input_tokens":1234,"output_tokens":0,"cache_read_tokens":0,"cache_creation_input_tokens":0,"thinking_tokens":0,"context_tokens":1234}` {
		t.Errorf("usage from usage_update: %s", res.Usage)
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
	if res.Text != "calls=initialize,session/resume,session/load,session/prompt" {
		t.Errorf("calls: %q", res.Text)
	}
}

func TestACPDefaultAgentRefused(t *testing.T) {
	_, events, err := runFake(t, "default-agent", Request{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "default agent") {
		t.Fatalf("error: %v", err)
	}
	for _, e := range events {
		if e.Text != "" {
			t.Fatalf("prompt was sent: %+v", e)
		}
	}
}

func TestACPNoCommandsRefused(t *testing.T) {
	_, events, err := runFake(t, "no-commands", Request{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "which agent") {
		t.Fatalf("error: %v", err)
	}
	for _, e := range events {
		if e.Text != "" {
			t.Fatalf("prompt was sent: %+v", e)
		}
	}
}

func TestACPToS(t *testing.T) {
	_, _, err := runFake(t, "tos", Request{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), agyToS) {
		t.Fatalf("error: %v", err)
	}
}

func TestACPBadEffortStillRuns(t *testing.T) {
	if _, _, err := runFake(t, "x", Request{Prompt: "hi", Effort: "medium"}); err != nil {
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
		_, err := runAgyACP(ctx, os.Args[0], t.TempDir(), Request{Prompt: "hi", Dir: t.TempDir()}, func(e Event) {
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
	if err == nil || !strings.Contains(err.Error(), "without a reply") {
		t.Fatalf("error: %v", err)
	}
	_, _, err = runFake(t, "refusal", Request{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("refusal: %v", err)
	}
}

// TestAgyRunSuspends goes through Agy.Run, so the agent file, the pacer and
// the suspension check wrap the ACP turn.
func TestAgyRunSuspends(t *testing.T) {
	defer agySuspendedAt.Store(0)
	oldLook, oldPace := agyLookPath, agyPace
	defer func() { agyLookPath, agyPace = oldLook, oldPace }()
	agyLookPath = func() (string, error) { return os.Args[0], nil }
	agyPace = newPacer(0, 0)
	agySuspendedAt.Store(0)
	home := t.TempDir()

	t.Setenv("FAKE_AGY_ACP", "x")
	res, err := Agy{Home: home}.Run(context.Background(), Request{Prompt: "hi", Dir: t.TempDir()}, func(Event) {})
	if err != nil || res.Session != "sess-new" {
		t.Fatalf("turn: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(home, "agy", ".agents", "agents", "abbot", "agent.md")); err != nil {
		t.Fatalf("agent file: %v", err)
	}
	for _, sc := range []string{"tos", "empty-tos"} {
		agySuspendedAt.Store(0)
		t.Setenv("FAKE_AGY_ACP", sc)
		if _, err := (Agy{Home: home}).Run(context.Background(), Request{Prompt: "hi", Dir: t.TempDir()}, func(Event) {}); err != errAgySuspended {
			t.Fatalf("%s: %v", sc, err)
		}
		if !agySuspended() {
			t.Fatalf("%s: not marked suspended", sc)
		}
	}
	// While suspended, no run starts.
	t.Setenv("FAKE_AGY_ACP", "x")
	if _, err := (Agy{Home: home}).Run(context.Background(), Request{Prompt: "hi", Dir: t.TempDir()}, func(Event) {}); err != errAgySuspended {
		t.Fatalf("suspended run: %v", err)
	}
}

func TestAgyAgentFile(t *testing.T) {
	home := t.TempDir()
	dir, err := writeAgyAgent(home)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(home, "agy") {
		t.Errorf("dir: %s", dir)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".agents", "agents", "abbot", "agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"\nname: abbot\n", "\nmainAgent: true\n", "\nsubagent: false\n", "\ninheritCustomizations: false\n",
		"\ntools: [read_file, write_file, edit_file, search_web]\n",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("agent file lacks %q:\n%s", want, got)
		}
	}
	// Naming MCP servers makes agy drop the agent for its default one.
	if strings.Contains(string(got), "mcpServers") {
		t.Errorf("agent file names MCP servers:\n%s", got)
	}
}

func TestParseAgyModels(t *testing.T) {
	got := parseAgyModels("Fetching available models...\ngemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\ngemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n")
	if len(got) != 2 || got[0].ID != "gemini-4-hydrogen-high" || got[1].Label != "Gemini 4 Hydrogen (Low)" {
		t.Fatalf("models: %+v", got)
	}
}

func TestInsideAny(t *testing.T) {
	dir := t.TempDir()
	for p, want := range map[string]bool{
		dir + "/a.txt":         true,
		dir + "/new/deep/b.md": true,
		dir:                    true,
		dir + "/../x":          false,
		dir + "x/y":            false,
		"relative/path":        false,
		"/etc/passwd":          false,
	} {
		if got := insideAny(p, []string{dir}); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
}
