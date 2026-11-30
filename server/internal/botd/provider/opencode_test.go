package provider

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Captured from opencode 2.4.3 (trimmed).
const openCodeStream = `{"type":"step_start","sessionID":"ses_1","part":{"type":"step-start"}}
{"type":"tool_use","sessionID":"ses_1","part":{"type":"tool","tool":"write","state":{"status":"completed","input":{"path":"hello.txt","content":"hi"}}}}
{"type":"step_finish","sessionID":"ses_1","part":{"type":"step-finish","reason":"tool-calls","cost":0,"tokens":{"input":9743,"output":20,"reasoning":0,"cache":{"read":2048,"write":0}}}}
{"type":"step_start","sessionID":"ses_1","part":{"type":"step-start"}}
{"type":"text","sessionID":"ses_1","part":{"type":"text","text":"I wrote it."}}
{"type":"text","sessionID":"ses_1","part":{"type":"text","text":"done"}}
{"type":"step_finish","sessionID":"ses_1","part":{"type":"step-finish","reason":"stop","cost":0.01,"tokens":{"input":52,"output":3,"reasoning":7,"cache":{"read":11776,"write":5}}}}
`

func TestParseOpenCodeStream(t *testing.T) {
	var text strings.Builder
	var tools []string
	var session string
	res, err := parseOpenCodeStream(strings.NewReader(openCodeStream), func(e Event) {
		switch {
		case e.Session != "":
			session = e.Session
		case e.Tool != nil:
			tools = append(tools, e.Tool.Name+":"+e.Tool.State)
		default:
			text.WriteString(e.Text)
		}
	})
	if err != nil || res == nil {
		t.Fatalf("parse: %v %v", res, err)
	}
	if session != "ses_1" || res.Session != "ses_1" {
		t.Fatalf("session %q %q", session, res.Session)
	}
	if text.String() != "I wrote it.\n\ndone" || res.Text != "I wrote it.\n\ndone" {
		t.Fatalf("text %q / %q", text.String(), res.Text)
	}
	if !slices.Equal(tools, []string{"write:start", "write:done"}) {
		t.Fatalf("tools %v", tools)
	}
	var u map[string]float64
	json.Unmarshal(res.Usage, &u)
	if u["input_tokens"] != 9795 || u["output_tokens"] != 23 || u["cache_read_tokens"] != 13824 ||
		u["cache_creation_input_tokens"] != 5 || u["thinking_tokens"] != 7 || u["cost"] != 0.01 {
		t.Fatalf("usage %s", res.Usage)
	}
}

func TestParseOpenCodeError(t *testing.T) {
	line := `{"type":"error","sessionID":"ses_2","error":{"type":"provider.no-route","message":"Model unavailable: nope/nothing"}}`
	_, err := parseOpenCodeStream(strings.NewReader(line), func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "Model unavailable") {
		t.Fatalf("err %v", err)
	}
	line = `{"type":"error","error":{"message":"Missing API key"}}`
	if _, err := parseOpenCodeStream(strings.NewReader(line), func(Event) {}); err == nil || !strings.Contains(err.Error(), "botd's environment") {
		t.Fatalf("key hint: %v", err)
	}
	res, err := parseOpenCodeStream(strings.NewReader(""), func(Event) {})
	if res != nil || err != nil {
		t.Fatalf("empty stream: %v %v", res, err)
	}
}

func TestOpenCodeArgsAndConfig(t *testing.T) {
	args := openCodeArgs(Request{Prompt: "hi", Model: "opencode-go/glm-5.3", Effort: "low"})
	want := []string{"run", "--standalone", "--format", "json", "--agent", "abbot", "-m", "opencode-go/glm-5.3#low", "--archived", "--", "hi"}
	if !slices.Equal(args, want) {
		t.Fatalf("args %v", args)
	}
	args = openCodeArgs(Request{Prompt: "again", Session: "ses_1"})
	if !slices.Contains(args, "-s") || slices.Contains(args, "--archived") || slices.Contains(args, "-m") {
		t.Fatalf("resume args %v", args)
	}
	cfg := openCodeConfig(Request{
		Browser: &MCPServer{Command: "/bin/botd", Args: []string{"browser-mcp", "--agent", "a1"}},
		Bot:     &MCPServer{Command: "/bin/botd", Args: []string{"mcp", "--turn", "t1"}},
		Dir:     "/h/rooms/r1", WritableDirs: []string{"/h/agents/a1/memory"},
	})
	for _, s := range []string{`"shell","resource":"*","effect":"deny"`, `"../*"`, `"bot-browser":{"command":["/bin/botd","browser-mcp","--agent","a1"],"type":"local"}`,
		`"resource":"/h/agents/a1/memory/*","effect":"allow"`, `"resource":"../../agents/a1/memory/*","effect":"allow"`,
		`"bot":{"command":["/bin/botd","mcp","--turn","t1"],"type":"local"}`, `"automations":false`} {
		if !strings.Contains(cfg, s) {
			t.Fatalf("config %s lacks %s", cfg, s)
		}
	}
	if strings.Contains(openCodeConfig(Request{}), "mcp") {
		t.Fatal("no browser, no mcp")
	}
	m := parseOpenCodeModels("opencode/b\n\nopencode-go/a\nWARN something\n")
	if len(m) != 2 || m[0].ID != "opencode-go/a" {
		t.Fatalf("models %v", m)
	}
}
