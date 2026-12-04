package dispatch

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunset-valley/abbot/server/internal/store"
)

func names(agents []store.Agent) string {
	var out []string
	for _, a := range agents {
		out = append(out, a.Name)
	}
	return strings.Join(out, ",")
}

func TestMentions(t *testing.T) {
	agents := []store.Agent{{ID: "1", Name: "Ada"}, {ID: "2", Name: "bob-2"}, {ID: "3", Name: "Cy"}, {ID: "4", Name: "Cy Twombly"}}
	cases := map[string]string{
		"@ada hi":                 "Ada",
		"hi @BOB-2, and @ada":     "bob-2,Ada",
		"@ada @ada":               "Ada",
		"mail me@ada.dev":         "",
		"@adam is not ada":        "",
		"(@cy) thoughts?":         "Cy",
		"no mention at all":       "",
		"line one\n@bob-2 line 2": "bob-2",
		"@cy twombly, paint":      "Cy Twombly",
		"@cy two and @Cy Twombly": "Cy,Cy Twombly",
		"@cy twomblyx":            "Cy",
	}
	for body, want := range cases {
		if got := names(Mentions(body, agents)); got != want {
			t.Errorf("Mentions(%q) = %q, want %q", body, got, want)
		}
	}
}

func TestMentionsAll(t *testing.T) {
	cases := map[string]bool{
		"@all hi":         true,
		"hi @ALL.":        true,
		"@everyone":       true,
		"@所有人 看一下":        true,
		"@allison":        false,
		"mail me@all.dev": false,
		"all of you":      false,
	}
	for body, want := range cases {
		if got := MentionsAll(body); got != want {
			t.Errorf("MentionsAll(%q) = %v, want %v", body, got, want)
		}
	}
}

func TestNoReply(t *testing.T) {
	for _, s := range []string{"NO_REPLY", " `NO_REPLY`.", "Not for me.\nNO_REPLY"} {
		if !isNoReply(s) {
			t.Errorf("isNoReply(%q) = false", s)
		}
	}
	if isNoReply("Sure, I can help.") {
		t.Error("a reply is not a pass")
	}
	for s, want := range map[string]bool{"": true, "NO": true, "`NO_RE": true, "NO_REPLY": true, "No,": false, "Hi": false} {
		if got := mayBeNoReply(s); got != want {
			t.Errorf("mayBeNoReply(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestBuildPrompt(t *testing.T) {
	agent := store.Agent{ID: "a1", Name: "Ada", SystemPrompt: "Be brief."}
	room := store.Room{Name: "Plans"}
	history := []store.Message{
		{AuthorName: "owner", Body: "@ada hi"},
		{AgentID: "a1", AuthorName: "Ada", Body: "hello"},
	}
	fresh := BuildPrompt(agent, room, history, true, "")
	if !strings.Contains(fresh, "You are Ada") || !strings.Contains(fresh, "Be brief.") || !strings.Contains(fresh, "Ada: hello") {
		t.Fatalf("fresh prompt: %q", fresh)
	}
	attached := BuildPrompt(agent, room, []store.Message{
		{AuthorKind: "owner", AuthorName: "owner", Body: "@ada look", Files: []string{"uploads/a.png"}},
		{AuthorKind: "agent", AgentID: "a2", AuthorName: "Bo", Body: "done", Files: []string{"out.md"}},
	}, true, "")
	if !strings.Contains(attached, "owner: @ada look\n(Attached, in your working directory: uploads/a.png)") || strings.Contains(attached, "out.md") {
		t.Fatalf("attached prompt: %q", attached)
	}
	resumed := BuildPrompt(agent, room, history, false, "")
	if strings.Contains(resumed, "You are Ada") || strings.Contains(resumed, "Ada: hello") || !strings.Contains(resumed, "owner: @ada hi") {
		t.Fatalf("resumed prompt: %q", resumed)
	}
}

func TestContextTokens(t *testing.T) {
	cases := map[string]int{
		`{"input_tokens":52,"cache_read_tokens":11776,"cache_creation_input_tokens":5,"output_tokens":3}`: 11833,
		// botd reports the last call's input apart from the summed usage.
		`{"input_tokens":9795,"cache_read_tokens":13824,"context_tokens":11833}`: 11833,
		``:         0,
		`not json`: 0,
	}
	for in, want := range cases {
		if got := ContextTokens(json.RawMessage(in)); got != want {
			t.Errorf("ContextTokens(%s) = %d, want %d", in, got, want)
		}
	}
	if b := Breakdown(json.RawMessage(`{"input_tokens":52,"cache_read_tokens":11776,"cache_creation_input_tokens":5,"output_tokens":3,"thinking_tokens":7}`)); b != (Tokens{Input: 52, CacheRead: 11776, CacheWrite: 5, Output: 3, Thinking: 7, Context: 11833}) {
		t.Errorf("breakdown: %+v", b)
	}
	if DefaultContext.Validate() != nil {
		t.Fatal("defaults must be valid")
	}
	for _, c := range []ContextConfig{{Messages: 0, TokenLimit: 0}, {Messages: 300}, {Messages: 10, TokenLimit: 500}} {
		if c.Validate() == nil {
			t.Errorf("%+v should be invalid", c)
		}
	}
}

func TestLibrarianFor(t *testing.T) {
	if p := LibrarianFor(store.Agent{Provider: "opencode", Model: "m"}); p != (LibrarianProfile{Model: "m", Effort: LibrarianEffort}) {
		t.Fatalf("profile: %+v", p)
	}
	if p := LibrarianFor(store.Agent{Provider: "opencode", Model: "m", Effort: "high"}); p.Effort != "high" {
		t.Fatalf("own effort not kept: %+v", p)
	}
}

func TestDefaultEffort(t *testing.T) {
	if DefaultEffort(true, false) != LibrarianEffort || DefaultEffort(false, true) != MailEffort || DefaultEffort(false, false) != AgentEffort {
		t.Fatal("role defaults")
	}
}
