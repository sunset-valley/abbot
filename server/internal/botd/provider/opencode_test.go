package provider

import (
	"encoding/json"
	"errors"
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
		u["cache_creation_input_tokens"] != 5 || u["thinking_tokens"] != 7 || u["cost"] != 0.01 ||
		u["context_tokens"] != 11833 { // the last step's input, not the sum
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
	for _, s := range []string{`"bot-browser":{"command":["/bin/botd","browser-mcp","--agent","a1"],"type":"local"}`,
		`"bot":{"command":["/bin/botd","mcp","--turn","t1"],"type":"local"}`, `"automations":false`} {
		if !strings.Contains(cfg, s) {
			t.Fatalf("config %s lacks %s", cfg, s)
		}
	}
	rules := func(cfg, path string) []string {
		var c map[string]any
		if err := json.Unmarshal([]byte(cfg), &c); err != nil {
			t.Fatal(err)
		}
		var list []any
		if path == "policies" {
			list, _ = c["policies"].([]any)
		} else {
			list = c["agents"].(map[string]any)["abbot"].(map[string]any)["permissions"].([]any)
		}
		var out []string
		for _, r := range list {
			m := r.(map[string]any)
			out = append(out, m["action"].(string)+" "+m["resource"].(string)+" "+m["effect"].(string))
		}
		return out
	}
	if got := rules(cfg, "policies"); !slices.Equal(got, []string{"mcp.use * deny", "mcp.use bot-browser allow", "mcp.use bot allow"}) {
		t.Fatalf("policies %v", got)
	}
	want = []string{"* * deny", "read * allow", "glob * allow", "grep * allow", "list * allow", "edit * allow",
		"webfetch * allow", "websearch * allow", "external_directory * allow",
		"read *.env ask", "read *.env.* ask", "read *.env.example allow", "bot-browser_* * allow", "bot_* * allow",
		"execute * allow", "shell * deny", "edit ../* deny", "edit /* deny",
		"edit /h/agents/a1/memory/* allow", "edit ../../agents/a1/memory/* allow"}
	if got := rules(cfg, "agent"); !slices.Equal(got, want) {
		t.Fatalf("permissions %v", got)
	}
	// A routine run gets only the bot server.
	cfg = openCodeConfig(Request{Bot: &MCPServer{Command: "/bin/botd"}, Dir: "/h/rooms/r1"})
	if got := rules(cfg, "policies"); !slices.Equal(got, []string{"mcp.use * deny", "mcp.use bot allow"}) {
		t.Fatalf("routine policies %v", got)
	}
	if got := rules(cfg, "agent"); slices.Contains(got, "bot-browser_* * allow") || !slices.Contains(got, "bot_* * allow") {
		t.Fatalf("routine permissions %v", got)
	}
	// No servers: none configured, every MCP server blocked, no code mode.
	cfg = openCodeConfig(Request{})
	if strings.Contains(cfg, `"servers"`) || slices.Contains(rules(cfg, "agent"), "execute * allow") {
		t.Fatalf("no servers: %s", cfg)
	}
	if got := rules(cfg, "policies"); !slices.Equal(got, []string{"mcp.use * deny"}) {
		t.Fatalf("no-server policies %v", got)
	}
	m := parseOpenCodeModels("opencode/b\n\nopencode-go/a\nWARN something\n")
	if len(m) != 2 || m[0].ID != "opencode-go/a" {
		t.Fatalf("models %v", m)
	}
}

// A reply that printed the patch as text (the shape seen once with
// cpa/gpt-6.1-sol: the envelope as the whole reply, no tool call).
const openCodePrintedPatch = `{"type":"step_start","sessionID":"ses_p","part":{"type":"step-start"}}
{"type":"text","sessionID":"ses_p","part":{"type":"text","text":"*** Begin Patch\n*** Add File: hello2.md\n+hello again\n*** End Patch"}}
{"type":"step_finish","sessionID":"ses_p","part":{"type":"step-finish","reason":"stop","cost":0.01,"tokens":{"input":100,"output":20,"reasoning":0,"cache":{"read":0,"write":0}}}}
`

// The retry, as captured from opencode 2.4.3 (trimmed): a completed patch.
const openCodeAppliedPatch = `{"type":"step_start","sessionID":"ses_p","part":{"type":"step-start"}}
{"type":"tool_use","sessionID":"ses_p","part":{"type":"tool","tool":"patch","state":{"status":"completed","input":{"patchText":"*** Begin Patch\n*** Add File: hello2.md\n+hello again\n*** End Patch\n"},"output":"Success. Updated the following files:\nA hello2.md"}}}
{"type":"step_finish","sessionID":"ses_p","part":{"type":"step-finish","reason":"tool-calls","cost":0,"tokens":{"input":200,"output":30,"reasoning":0,"cache":{"read":0,"write":0}}}}
{"type":"step_start","sessionID":"ses_p","part":{"type":"step-start"}}
{"type":"text","sessionID":"ses_p","part":{"type":"text","text":"DONE"}}
{"type":"step_finish","sessionID":"ses_p","part":{"type":"step-finish","reason":"stop","cost":0.02,"tokens":{"input":10,"output":2,"reasoning":1,"cache":{"read":300,"write":0}}}}
`

// A denied patch, as captured from opencode 2.4.3 (trimmed).
const openCodeDeniedPatch = `{"type":"step_start","sessionID":"ses_p","part":{"type":"step-start"}}
{"type":"tool_use","sessionID":"ses_p","part":{"type":"tool","tool":"patch","state":{"status":"error","input":{"patchText":"*** Begin Patch\n*** Add File: ../x.md\n+x\n*** End Patch\n"},"error":"Permission denied: edit"}}}
{"type":"step_finish","sessionID":"ses_p","part":{"type":"step-finish","reason":"tool-calls","cost":0,"tokens":{"input":5,"output":5,"reasoning":0,"cache":{"read":0,"write":0}}}}
{"type":"step_start","sessionID":"ses_p","part":{"type":"step-start"}}
{"type":"text","sessionID":"ses_p","part":{"type":"text","text":"*** Begin Patch\n*** Add File: ../x.md\n+x\n*** End Patch"}}
{"type":"step_finish","sessionID":"ses_p","part":{"type":"step-finish","reason":"stop","cost":0,"tokens":{"input":5,"output":5,"reasoning":0,"cache":{"read":0,"write":0}}}}
`

func TestPrintedPatch(t *testing.T) {
	envelope := "*** Begin Patch\n*** Update File: a.md\n@@\n-x\n+y\n*** End Patch"
	for _, c := range []struct {
		text   string
		edited bool
		want   bool
	}{
		{envelope, false, true},
		{envelope, true, false},
		{"Here it is:\n```\n" + envelope + "\n```\nDONE", false, true},
		{"*** Begin Patch\n*** Delete File: a.md\n*** End Patch\n", false, true},
		{"*** Begin Patch\n+y\n*** End Patch", false, false},      // no file header
		{"*** Begin Patch\n*** Add File: a.md\n+y", false, false}, // never ends
		{"DONE", false, false},
		{"I used *** Begin Patch *** Add File: a *** End Patch inline", false, false},
	} {
		if got := printedPatch(c.text, c.edited); got != c.want {
			t.Errorf("printedPatch(%q, %v) = %v", c.text, c.edited, got)
		}
	}
	turn, err := readOpenCodeStream(strings.NewReader(openCodeAppliedPatch), func(Event) {})
	if err != nil || !turn.edited || !turn.fileTool {
		t.Fatalf("applied: %+v %v", turn, err)
	}
	turn, err = readOpenCodeStream(strings.NewReader(openCodeDeniedPatch), func(Event) {})
	if err != nil || turn.edited || !turn.fileTool || !printedPatch(turn.text, turn.edited) {
		t.Fatalf("denied: %+v %v", turn, err)
	}
	turn, _ = readOpenCodeStream(strings.NewReader(openCodeStream), func(Event) {})
	if !turn.edited {
		t.Fatalf("write tool not counted: %+v", turn)
	}
}

func TestOpenCodePatchRetry(t *testing.T) {
	// fake runs the given streams in order and records the requests.
	fake := func(streams ...string) (func(Request) (openCodeTurn, error), *[]Request) {
		var reqs []Request
		return func(req Request) (openCodeTurn, error) {
			reqs = append(reqs, req)
			if len(reqs) > len(streams) {
				t.Fatalf("run %d not expected", len(reqs))
			}
			s := streams[len(reqs)-1]
			if s == "cancel" {
				return openCodeTurn{}, ErrCancelled
			}
			if s == "fail" {
				return openCodeTurn{}, errors.New("boom")
			}
			turn, err := readOpenCodeStream(strings.NewReader(s), func(Event) {})
			if turn == nil {
				return openCodeTurn{}, errors.New("no result")
			}
			return *turn, err
		}, &reqs
	}
	usage := func(res Result) map[string]float64 {
		var u map[string]float64
		json.Unmarshal(res.Usage, &u)
		return u
	}
	req := Request{Prompt: "make hello2.md", Model: "cpa/gpt-6.1-sol"}

	// Printed patch: one retry on the same session, its reply posted,
	// usage summed.
	run, reqs := fake(openCodePrintedPatch, openCodeAppliedPatch)
	var streamed strings.Builder
	res, err := runOpenCodeTurn(req, func(e Event) { streamed.WriteString(e.Text) }, run)
	if err != nil || res.Text != "DONE" || res.Session != "ses_p" || len(*reqs) != 2 {
		t.Fatalf("retry: %+v %v %d", res, err, len(*reqs))
	}
	if r := (*reqs)[1]; r.Session != "ses_p" || r.Prompt != openCodePatchRetry || r.Model != req.Model {
		t.Fatalf("retry request %+v", r)
	}
	if args := openCodeArgs((*reqs)[1]); !slices.Contains(args, "-s") || slices.Contains(args, "--archived") {
		t.Fatalf("retry args %v", args)
	}
	if streamed.String() != "\n\n" {
		t.Fatalf("streamed %q", streamed.String())
	}
	if u := usage(res); u["input_tokens"] != 310 || u["output_tokens"] != 52 || u["cache_read_tokens"] != 300 ||
		u["thinking_tokens"] != 1 || u["cost"] != 0.03 || u["context_tokens"] != 310 {
		t.Fatalf("usage %s", res.Usage)
	}

	// A turn that applied its patch is not retried.
	run, reqs = fake(openCodeAppliedPatch)
	if res, err := runOpenCodeTurn(req, func(Event) {}, run); err != nil || res.Text != "DONE" || len(*reqs) != 1 {
		t.Fatalf("no retry: %+v %v", res, err)
	}

	// At most one retry: printed again, so the first reply stands, with
	// both runs' usage.
	run, reqs = fake(openCodePrintedPatch, openCodePrintedPatch)
	res, err = runOpenCodeTurn(req, func(Event) {}, run)
	if err != nil || len(*reqs) != 2 || !strings.HasPrefix(res.Text, "*** Begin Patch") || usage(res)["input_tokens"] != 200 {
		t.Fatalf("second print: %+v %v %d", res, err, len(*reqs))
	}

	// A denied patch then printed text is retried; the retry called the
	// file tool, so its reply is posted.
	run, reqs = fake(openCodeDeniedPatch, openCodeAppliedPatch)
	if res, err := runOpenCodeTurn(req, func(Event) {}, run); err != nil || res.Text != "DONE" || len(*reqs) != 2 {
		t.Fatalf("denied retry: %+v %v", res, err)
	}

	// A failed retry posts the first reply with its own usage.
	run, _ = fake(openCodePrintedPatch, "fail")
	res, err = runOpenCodeTurn(req, func(Event) {}, run)
	if err != nil || !strings.HasPrefix(res.Text, "*** Begin Patch") || usage(res)["input_tokens"] != 100 {
		t.Fatalf("failed retry: %+v %v", res, err)
	}

	// A cancelled retry cancels the turn.
	run, _ = fake(openCodePrintedPatch, "cancel")
	if _, err := runOpenCodeTurn(req, func(Event) {}, run); !errors.Is(err, ErrCancelled) {
		t.Fatalf("cancelled retry: %v", err)
	}

	// A first run that fails is not retried.
	run, reqs = fake("fail")
	if _, err := runOpenCodeTurn(req, func(Event) {}, run); err == nil || len(*reqs) != 1 {
		t.Fatalf("failed first run: %v", err)
	}
}

// A routine run narrates between tool calls; Final keeps only the answer.
func TestOpenCodeFinalText(t *testing.T) {
	text := func(s string) string {
		return `{"type":"text","sessionID":"s","part":{"type":"text","text":"` + s + `"}}` + "\n"
	}
	tool := `{"type":"tool_use","sessionID":"s","part":{"type":"tool","tool":"bash","state":{"status":"completed"}}}` + "\n"
	step := `{"type":"step_finish","sessionID":"s","part":{"type":"step-finish","tokens":{"cache":{}}}}` + "\n"
	cases := []struct{ stream, final string }{
		{text("Opening the page.") + tool + text("Scrolled to the end.") + tool + text("NOTHING_NEW") + step, "NOTHING_NEW"},
		{text("Checking.") + tool + text("Two new mails.") + text("Both from Ann.") + step, "Two new mails.\n\nBoth from Ann."},
		{tool + text("All done.") + step, ""}, // no commentary before: Text is the answer
		{text("Report.") + tool + step, ""},   // nothing after the last call
		{text("Just an answer.") + step, ""},  // no tools
	}
	for i, c := range cases {
		res, err := parseOpenCodeStream(strings.NewReader(c.stream), func(Event) {})
		if err != nil || res == nil {
			t.Fatalf("%d: %v %v", i, res, err)
		}
		if res.Final != c.final {
			t.Errorf("%d: final %q, want %q", i, res.Final, c.final)
		}
	}
}
