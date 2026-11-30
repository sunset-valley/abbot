package provider

import (
	"strings"
	"testing"
)

func collect(events *[]string) func(Event) {
	return func(e Event) {
		switch {
		case e.Session != "":
			*events = append(*events, "session:"+e.Session)
		case e.Tool != nil:
			*events = append(*events, "tool:"+e.Tool.Name+":"+e.Tool.State)
		default:
			*events = append(*events, "text:"+e.Text)
		}
	}
}

// Shapes from Claude Code 2.1 stream-json with --include-partial-messages.
const claudeStream = `{"type":"system","subtype":"hook_started","session_id":"s1"}
{"type":"system","subtype":"init","session_id":"s1","tools":["Read"]}
{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","name":"Read"}}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read"}]}}
{"type":"user","message":{"content":[{"type":"tool_result"}]}}
{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"do"}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ne"}}}
{"type":"result","subtype":"success","is_error":false,"result":"done","session_id":"s1","usage":{"input_tokens":3}}
`

func TestParseClaudeStream(t *testing.T) {
	var events []string
	res, err := parseClaudeStream(strings.NewReader(claudeStream), collect(&events))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(events, "|"); got != "session:s1|tool:Read:start|tool:Read:done|text:do|text:ne" {
		t.Fatalf("events %q", got)
	}
	if res.Session != "s1" || res.Text != "done" || !strings.Contains(string(res.Usage), "input_tokens") {
		t.Fatalf("result %+v", res)
	}
}

// Recorded from Claude Code 2.1.326 with an expired login.
func TestParseClaudeStreamError(t *testing.T) {
	line := `{"type":"result","subtype":"success","is_error":true,"result":"Failed to authenticate: OAuth session expired","session_id":"s1"}`
	_, err := parseClaudeStream(strings.NewReader(line), func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "OAuth session expired") {
		t.Fatalf("got %v", err)
	}
}

// Recorded from codex-cli 0.170.0 (paths and outputs shortened).
const codexStream = `{"type":"thread.started","thread_id":"t1"}
{"type":"item.completed","item":{"id":"item_0","type":"error","message":"Configured service tier is not advertised"}}
{"type":"turn.started"}
{"type":"item.completed","item":{"id":"item_1","type":"agent_message","text":"I'll read note.txt."}}
{"type":"item.started","item":{"id":"item_2","type":"command_execution","command":"sed -n 1,200p note.txt","status":"in_progress"}}
{"type":"item.completed","item":{"id":"item_2","type":"command_execution","command":"sed -n 1,200p note.txt","exit_code":0}}
{"type":"item.started","item":{"id":"item_4","type":"file_change","changes":[{"path":"/x/rev.txt","kind":"add"}],"status":"in_progress"}}
{"type":"item.completed","item":{"id":"item_4","type":"file_change","changes":[{"path":"/x/rev.txt","kind":"add"}],"status":"completed"}}
{"type":"item.completed","item":{"id":"item_5","type":"agent_message","text":"done"}}
{"type":"turn.completed","usage":{"input_tokens":78035,"output_tokens":534}}
`

func TestParseCodexStream(t *testing.T) {
	var events []string
	res, err := parseCodexStream(strings.NewReader(codexStream), collect(&events))
	if err != nil {
		t.Fatal(err)
	}
	want := "session:t1|text:I'll read note.txt.|tool:shell:start|tool:shell:done|tool:edit:start|tool:edit:done|text:\n\n|text:done"
	if got := strings.Join(events, "|"); got != want {
		t.Fatalf("events\n got %q\nwant %q", got, want)
	}
	if res.Session != "t1" || res.Text != "done" {
		t.Fatalf("result %+v", res)
	}
}

func TestParseCodexStreamFailure(t *testing.T) {
	stream := `{"type":"thread.started","thread_id":"t1"}
{"type":"error","message":"model not supported"}
{"type":"turn.failed","error":{"message":"The model is not supported when using Codex with a ChatGPT account."}}`
	_, err := parseCodexStream(strings.NewReader(stream), func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("got %v", err)
	}
}

func TestParseCodexModels(t *testing.T) {
	out := `{"models":[{"slug":"hidden","display_name":"H","visibility":"hide"},{"slug":"gpt-x","display_name":"GPT-X","visibility":"list"}]}`
	models := parseCodexModels(out)
	if len(models) != 1 || models[0].ID != "gpt-x" || models[0].Label != "GPT-X" {
		t.Fatalf("got %+v", models)
	}
}

func TestBrowserArgs(t *testing.T) {
	b := &MCPServer{Command: "/opt/bot d/botd", Args: []string{"browser-mcp", "--agent", "agent_1"}}
	bot := &MCPServer{Command: "/opt/bot d/botd", Args: []string{"mcp", "--turn", "turn_1"}}
	req := Request{Browser: b, Bot: bot}
	got := strings.Join(codexMCPArgs(Request{Browser: b}), " ")
	want := `-c mcp_servers.bot-browser.command="/opt/bot d/botd" -c mcp_servers.bot-browser.args=["browser-mcp","--agent","agent_1"]`
	if got != want {
		t.Fatalf("codex args\n got %s\nwant %s", got, want)
	}
	if got := strings.Join(codexMCPArgs(req), " "); !strings.Contains(got, `-c mcp_servers.bot.args=["mcp","--turn","turn_1"]`) {
		t.Fatalf("codex bot args %s", got)
	}
	c := claudeMCPArgs(req)
	if len(c) != 3 || c[0] != "--mcp-config" || c[2] != "--strict-mcp-config" || !strings.Contains(c[1], `"bot-browser":{"args":["browser-mcp","--agent","agent_1"],"command":"/opt/bot d/botd"}`) || !strings.Contains(c[1], `"bot":{"args":["mcp","--turn","turn_1"]`) {
		t.Fatalf("claude args %q", c)
	}
	if claudeAllowed(req) != claudeTools+",mcp__bot-browser,mcp__bot" || claudeAllowed(Request{}) != claudeTools {
		t.Fatal("claude allowed tools")
	}
	if got := strings.Join(codexWritableArgs([]string{"/h/agents/a/memory"}), " "); got != `-c sandbox_workspace_write.writable_roots=["/h/agents/a/memory"]` {
		t.Fatalf("codex writable %s", got)
	}
	if codexMCPArgs(Request{}) != nil || claudeMCPArgs(Request{}) != nil || codexWritableArgs(nil) != nil {
		t.Fatal("no browser should add no args")
	}
}
