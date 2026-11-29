package dispatch

import (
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
	agents := []store.Agent{{ID: "1", Name: "Ada"}, {ID: "2", Name: "bob-2"}, {ID: "3", Name: "Cy"}}
	cases := map[string]string{
		"@ada hi":                 "Ada",
		"hi @BOB-2, and @ada":     "bob-2,Ada",
		"@ada @ada":               "Ada",
		"mail me@ada.dev":         "",
		"@adam is not ada":        "",
		"(@cy) thoughts?":         "Cy",
		"no mention at all":       "",
		"line one\n@bob-2 line 2": "bob-2",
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
