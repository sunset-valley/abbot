package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func TestAskOwnerCard(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Trip"}, &room)
	var ada store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &ada)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+ada.ID, nil, nil)

	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@ada plan my trip"}, nil)
	start := daemon.expectStart()
	tools := "/api/daemon/turns/" + start.TurnID + "/tools"
	res := e.raw("GET", tools, token, "")
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), `"ask_owner"`) {
		t.Fatalf("tools %s", body)
	}
	call := func(args string) string {
		res := e.raw("POST", tools+"/ask_owner", token, args)
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	if out := call(`{"questions":[{"question":"Where?","options":[{"label":"Tokyo"}]}]}`); !strings.Contains(out, `"error"`) {
		t.Fatalf("one option accepted: %s", out)
	}
	if out := call(`{"questions":[]}`); !strings.Contains(out, `"error"`) {
		t.Fatalf("no questions accepted: %s", out)
	}
	ask := `{"title":"Trip","questions":[
		{"question":"Where?","options":[{"label":"Tokyo","description":"Food"},{"label":"Kyoto"},{"label":"tokyo"}]},
		{"question":"How long?","options":[{"label":"A week"},{"label":"Two weeks"}]}]}`
	if out := call(ask); !strings.Contains(out, "Showed the owner a card with 2 question(s)") {
		t.Fatalf("ask_owner %s", out)
	}
	if out := call(ask); !strings.Contains(out, "already asked") {
		t.Fatalf("second card accepted: %s", out)
	}
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "A few questions first."})
	msgs := e.waitMessage(room.ID, func(ms []store.Message) bool { return len(ms) == 2 && ms[1].Status == store.StatusComplete })
	reply := msgs[1]
	if len(reply.Cards) != 1 || reply.Cards[0].Kind != store.CardChoice || len(reply.Cards[0].Questions) != 2 ||
		len(reply.Cards[0].Questions[0].Options) != 2 || reply.Cards[0].AnsweredAt != nil {
		t.Fatalf("card %+v", reply.Cards)
	}
	card := reply.Cards[0]
	answer := "/api/messages/" + reply.ID + "/cards/" + card.ID + "/answer"

	bad := []map[string]any{
		{"answers": []map[string]any{{"option": 0}}},
		{"answers": []map[string]any{{"option": 0}, {"option": 2}}},
		{"answers": []map[string]any{{"option": 0}, {"other": true, "text": "  "}}},
	}
	for _, b := range bad {
		if code := e.do("POST", answer, b, nil); code != http.StatusBadRequest {
			t.Fatalf("bad answers %v: %d", b, code)
		}
	}
	if code := e.do("POST", "/api/messages/"+reply.ID+"/cards/nope/answer", map[string]any{"answers": []any{}}, nil); code != http.StatusNotFound {
		t.Fatalf("unknown card: %d", code)
	}

	// Answering posts the owner's message and wakes Ada though it names
	// nobody.
	var posted store.Message
	good := map[string]any{"answers": []map[string]any{{"option": 1}, {"other": true, "text": "Ten days"}}}
	if code := e.do("POST", answer, good, &posted); code != http.StatusCreated {
		t.Fatalf("answer: %d", code)
	}
	want := "> Where?\n\nKyoto\n\n> How long?\n\nTen days"
	if posted.AuthorKind != "owner" || posted.Body != want {
		t.Fatalf("posted %+v", posted)
	}
	next := daemon.expectStart()
	if !strings.Contains(next.Prompt, "Ten days") {
		t.Fatalf("next prompt %q", next.Prompt)
	}
	if code := e.do("POST", answer, good, nil); code != http.StatusConflict {
		t.Fatalf("second answer: %d", code)
	}
	got, _ := e.store.GetMessage(t.Context(), reply.ID)
	c := got.Cards[0]
	b, _ := json.Marshal(c.Answers)
	if c.AnsweredAt == nil || string(b) != `[{"option":1,"text":"Kyoto"},{"option":2,"other":true,"text":"Ten days"}]` {
		t.Fatalf("answers %s", b)
	}
	if text := c.Text(); !strings.Contains(text, "answered") || !strings.Contains(text, "→ Ten days") {
		t.Fatalf("text %q", text)
	}
}
