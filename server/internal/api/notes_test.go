package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func TestRoomMemoryAndNotes(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Launch"}, &room)
	var ada store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &ada)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+ada.ID, nil, nil)

	// The brief is saved and announced as a system message.
	var updated store.Room
	if code := e.do("PATCH", "/api/rooms/"+room.ID, map[string]string{"brief": "Ship the beta by Friday."}, &updated); code != 200 || updated.Brief != "Ship the beta by Friday." {
		t.Fatalf("brief: %d %+v", code, updated)
	}
	msgs := e.waitMessage(room.ID, func(ms []store.Message) bool { return len(ms) == 1 })
	if msgs[0].AuthorKind != "system" || !strings.Contains(msgs[0].Body, "Ship the beta") {
		t.Fatalf("brief notice %+v", msgs[0])
	}

	// The owner keeps notes.
	var note store.Note
	if code := e.do("POST", "/api/rooms/"+room.ID+"/notes", map[string]string{"body": "We use Postgres."}, &note); code != 201 || note.AuthorKind != "owner" {
		t.Fatalf("add note: %d %+v", code, note)
	}
	e.do("PATCH", "/api/rooms/"+room.ID+"/notes/"+note.ID, map[string]string{"body": "We use Postgres 17."}, &note)
	if note.Body != "We use Postgres 17." {
		t.Fatalf("edit note %+v", note)
	}

	// botd renders the room memory folder.
	res := e.raw("GET", "/api/daemon/rooms/"+room.ID+"/memory", token, "")
	var mem struct {
		Files map[string]string `json:"files"`
	}
	json.NewDecoder(res.Body).Decode(&mem)
	if !strings.Contains(mem.Files["brief.md"], "Ship the beta") || !strings.Contains(mem.Files["notes.md"], "owner: We use Postgres 17.") {
		t.Fatalf("room memory %+v", mem.Files)
	}

	// A room turn gets the brief and the bot tools; room_note works while it
	// runs.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@Ada what did we decide?"}, nil)
	start := daemon.expectStart()
	if !start.Tools || start.DM || !strings.Contains(start.Prompt, "Ship the beta by Friday.") {
		t.Fatalf("start %+v", start)
	}
	tools := "/api/daemon/turns/" + start.TurnID + "/tools"
	res = e.raw("GET", tools, token, "")
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(string(body), `"room_note"`) {
		t.Fatalf("tools %d %s", res.StatusCode, body)
	}
	res = e.raw("POST", tools+"/room_note", token, `{"text":"Beta ships Friday; Ada owns the changelog."}`)
	body, _ = io.ReadAll(res.Body)
	if !strings.Contains(string(body), `"text":"Saved the note`) {
		t.Fatalf("room_note %s", body)
	}
	res = e.raw("POST", tools+"/room_note", token, `{"text":""}`)
	body, _ = io.ReadAll(res.Body)
	if !strings.Contains(string(body), `"error"`) {
		t.Fatalf("empty note accepted: %s", body)
	}
	res = e.raw("POST", tools+"/nope", token, `{}`)
	body, _ = io.ReadAll(res.Body)
	if !strings.Contains(string(body), "unknown tool") {
		t.Fatalf("unknown tool: %s", body)
	}
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Noted."})
	e.waitMessage(room.ID, func(ms []store.Message) bool { return len(ms) == 3 && ms[2].Status == store.StatusComplete })
	for i := 0; ; i++ {
		if res := e.raw("POST", tools+"/room_note", token, `{"text":"late"}`); res.StatusCode == http.StatusForbidden {
			break
		} else if i == 50 {
			t.Fatalf("note after the turn: %d", res.StatusCode)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var notes []store.Note
	e.do("GET", "/api/rooms/"+room.ID+"/notes", nil, &notes)
	if len(notes) < 2 || notes[1].AuthorName != "Ada" || notes[1].AuthorKind != "agent" {
		t.Fatalf("notes %+v", notes)
	}
	if code := e.do("DELETE", "/api/rooms/"+room.ID+"/notes/"+notes[0].ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete note: %d", code)
	}

	// A DM has no brief, notes or bot tools.
	var dm store.Room
	e.do("GET", "/api/agents/"+ada.ID+"/dm", nil, &dm)
	if code := e.do("PATCH", "/api/rooms/"+dm.ID, map[string]string{"brief": "x"}, nil); code != http.StatusConflict {
		t.Fatalf("DM brief: %d", code)
	}
	if code := e.do("POST", "/api/rooms/"+dm.ID+"/notes", map[string]string{"body": "x"}, nil); code != http.StatusConflict {
		t.Fatalf("DM note: %d", code)
	}
	e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": "hi"}, nil)
	// DMs get the bot server too, for the routine tools.
	if start := daemon.expectStart(); !start.Tools || !start.DM {
		t.Fatalf("DM start %+v", start)
	}
}
