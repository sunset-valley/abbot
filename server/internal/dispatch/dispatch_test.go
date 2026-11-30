package dispatch

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunset-valley/abbot/server/internal/protocol"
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

func TestBuildPrompt(t *testing.T) {
	agent := store.Agent{ID: "a1", Name: "Ada", SystemPrompt: "Be brief."}
	room := store.Room{Name: "Plans"}
	history := []store.Message{
		{AuthorName: "owner", Body: "@ada hi"},
		{AgentID: "a1", AuthorName: "Ada", Body: "hello"},
	}
	fresh := BuildPrompt(agent, room, history, true)
	if !strings.Contains(fresh, "You are Ada") || !strings.Contains(fresh, "Be brief.") || !strings.Contains(fresh, "Ada: hello") {
		t.Fatalf("fresh prompt: %q", fresh)
	}
	resumed := BuildPrompt(agent, room, history, false)
	if strings.Contains(resumed, "You are Ada") || strings.Contains(resumed, "Ada: hello") || !strings.Contains(resumed, "owner: @ada hi") {
		t.Fatalf("resumed prompt: %q", resumed)
	}
}

func TestContextTokens(t *testing.T) {
	cases := map[string]int{
		`{"input_tokens":28824,"cache_read_tokens":74022,"output_tokens":950}`:                  102846, // agy
		`{"input_tokens":5,"cache_read_input_tokens":20000,"cache_creation_input_tokens":3000}`: 23005,  // claude
		`{"input_tokens":12000,"cached_input_tokens":8000,"output_tokens":100}`:                 12000,  // codex: input includes cached
		``:         0,
		`not json`: 0,
	}
	for in, want := range cases {
		if got := ContextTokens(json.RawMessage(in)); got != want {
			t.Errorf("ContextTokens(%s) = %d, want %d", in, got, want)
		}
	}
	if b := Breakdown(json.RawMessage(`{"input_tokens":12000,"cached_input_tokens":8000,"output_tokens":100,"reasoning_output_tokens":40}`)); b != (Tokens{Input: 4000, CacheRead: 8000, Output: 100, Thinking: 40}) {
		t.Errorf("codex breakdown: %+v", b)
	}
	if b := Breakdown(json.RawMessage(`{"input_tokens":28824,"cache_read_tokens":74022,"output_tokens":950,"thinking_tokens":30}`)); b != (Tokens{Input: 28824, CacheRead: 74022, Output: 950, Thinking: 30}) {
		t.Errorf("agy breakdown: %+v", b)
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
	agent := store.Agent{Provider: "codex", Model: "gpt-6-luna"}
	offers := func(ids ...string) store.Computer {
		var ms []protocol.Model
		for _, id := range ids {
			ms = append(ms, protocol.Model{ID: id})
		}
		return store.Computer{Providers: []protocol.ProviderStatus{{Name: "codex", Models: ms}}}
	}
	if p := LibrarianFor(agent, offers("gpt-6-luna", "gpt-5.6-luna")); p != (LibrarianProfile{Model: "gpt-5.6-luna", Effort: "low"}) {
		t.Fatalf("default profile: %+v", p)
	}
	if p := LibrarianFor(agent, offers("gpt-6-luna")); p.Model != "gpt-6-luna" || p.Effort != "low" {
		t.Fatalf("missing default model falls back to the agent's: %+v", p)
	}
	if p := LibrarianFor(store.Agent{Provider: "other", Model: "m"}, store.Computer{}); p != (LibrarianProfile{Model: "m"}) {
		t.Fatalf("unknown provider: %+v", p)
	}
	for _, name := range []string{"agy", "claude", "codex"} {
		if LibrarianDefaults[name].Model == "" {
			t.Errorf("no librarian default for %s", name)
		}
	}
}
