package provider

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// Recorded from agy 1.5.20 (paths shortened).
const agyStream = `{"event":"init","conversation_id":"conv-1","init":{"cwd":"/tmp/x","tools":["read_file"],"permission_mode":"request-review"}}
{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":0,"state":"DONE","step_type":"user_input"}}
{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"/tmp/x/note.txt"}}}}
{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":2,"state":"DONE","step_type":"tool","tool_name":"read_file"}}
not json
{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":5,"state":"ACTIVE","step_type":"agent_response","text_delta":"done"}}
{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":5,"state":"DONE","step_type":"agent_response","text_delta":"\n"}}
{"event":"result","result":{"conversation_id":"conv-1","status":"SUCCESS","response":"done\n","num_turns":1,"usage":{"input_tokens":10,"output_tokens":2}}}
`

func TestParseAgyStream(t *testing.T) {
	var events []string
	res, err := parseAgyStream(strings.NewReader(agyStream), func(e Event) {
		switch {
		case e.Session != "":
			events = append(events, "session:"+e.Session)
		case e.Tool != nil:
			events = append(events, "tool:"+e.Tool.Name+":"+e.Tool.State)
		default:
			events = append(events, "text:"+e.Text)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "session:conv-1|tool:read_file:start|tool:read_file:done|text:done|text:\n"
	if got := strings.Join(events, "|"); got != want {
		t.Fatalf("events\n got %q\nwant %q", got, want)
	}
	if res == nil || res.Session != "conv-1" || res.Text != "done\n" || !strings.Contains(string(res.Usage), "input_tokens") {
		t.Fatalf("result %+v", res)
	}
}

func TestParseAgyStreamFailure(t *testing.T) {
	_, err := parseAgyStream(strings.NewReader(`{"event":"result","result":{"status":"ERROR","response":"quota exceeded"}}`), func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("got %v", err)
	}
	res, err := parseAgyStream(strings.NewReader(`{"event":"init","conversation_id":"c"}`), func(Event) {})
	if res != nil || err != nil {
		t.Fatalf("stream without result: %v %v", res, err)
	}
}

func TestParseAgyModels(t *testing.T) {
	models := parseAgyModels("Fetching available models...\ngemini-a\tGemini A\ngemini-b\tGemini B (High)\n\n")
	if len(models) != 2 || models[1].ID != "gemini-b" || models[1].Label != "Gemini B (High)" {
		t.Fatalf("got %+v", models)
	}
}

func TestAgyArgsAllowBrowserAndWeb(t *testing.T) {
	args := agyArgs(Request{Prompt: "hi", Model: "m", Session: "s", ExtraDirs: []string{"/wiki"}})
	n := len(args)
	if n < 2 || args[n-2] != "--settings" || args[n-1] != `{"permissions":{"allow":["mcp(bot-browser/*)","read_url(*)"]}}` {
		t.Fatalf("settings: %q", args)
	}
	want := []string{"-p", "hi", "--output-format", "stream-json", "--mode", "accept-edits", "--model", "m", "--conversation", "s", "--add-dir", "/wiki"}
	for i, w := range want {
		if args[i] != w {
			t.Fatalf("arg %d = %q, want %q (%q)", i, args[i], w, args)
		}
	}
}

func TestAgyArgsEffort(t *testing.T) {
	args := strings.Join(agyArgs(Request{Prompt: "hi", Effort: "low"}), " ")
	if !strings.Contains(args, "--effort low") {
		t.Fatalf("effort missing: %s", args)
	}
	if strings.Contains(strings.Join(agyArgs(Request{Prompt: "hi"}), " "), "--effort") {
		t.Fatal("no effort when unset")
	}
}

func TestAgyErrorField(t *testing.T) {
	in := `{"event":"result","result":{"conversation_id":"","status":"ERROR","response":"","error":"authentication failed or timed out"}}`
	_, err := parseAgyStream(strings.NewReader(in), func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "authentication failed") || !strings.Contains(err.Error(), "sign in again") {
		t.Fatalf("error: %v", err)
	}
}

func TestAgySuspension(t *testing.T) {
	defer agySuspendedAt.Store(0)
	in := `{"event":"result","result":{"status":"ERROR","error":"This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product."}}`
	_, err := parseAgyStream(strings.NewReader(in), func(Event) {})
	if err == nil || !strings.Contains(err.Error(), agyToS) {
		t.Fatalf("error: %v", err)
	}
	if agySuspended() {
		t.Fatal("suspended before any refusal")
	}
	agySuspendedAt.Store(time.Now().Unix())
	if !agySuspended() {
		t.Fatal("not suspended after a refusal")
	}
	// A suspended agy fails fast, without starting the CLI.
	if _, err := (Agy{}).Run(context.Background(), Request{Prompt: "hi"}, func(Event) {}); err != errAgySuspended {
		t.Fatalf("run while suspended: %v", err)
	}
	agySuspendedAt.Store(time.Now().Add(-agySuspendHold - time.Minute).Unix())
	if agySuspended() {
		t.Fatal("still suspended after the hold")
	}
}

func TestPacerSerializesAndSpaces(t *testing.T) {
	p := newPacer(50*time.Millisecond, 0)
	release, err := p.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// A second run waits while the first is running.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := p.acquire(ctx); err == nil {
		t.Fatal("second run started while the first was running")
	}
	release()
	start := time.Now()
	release, err = p.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gap := time.Since(start); gap < 45*time.Millisecond {
		t.Fatalf("next run started after %v, want the minimum gap", gap)
	}
	release()
	// Cancelling during the gap gives the slot back.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel2()
	if _, err := p.acquire(ctx2); err == nil {
		t.Fatal("started inside the gap")
	}
	time.Sleep(60 * time.Millisecond)
	release, err = p.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestModelsCache(t *testing.T) {
	var c modelsCache
	if _, ok := c.get("1"); ok {
		t.Fatal("empty cache hit")
	}
	c.put("1", []protocol.Model{{ID: "m"}})
	if m, ok := c.get("1"); !ok || len(m) != 1 {
		t.Fatal("fresh entry missed")
	}
	if _, ok := c.get("2"); ok {
		t.Fatal("hit after the CLI version changed")
	}
	c.at = time.Now().Add(-agyModelsTTL - time.Minute)
	if _, ok := c.get("1"); ok {
		t.Fatal("hit after the TTL")
	}
}
