package api

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func TestTodos(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var ada store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &ada)
	var dm store.Room
	e.do("GET", "/api/agents/"+ada.ID+"/dm", nil, &dm)
	if dm.ID == "" {
		t.Fatal("no DM for Ada")
	}

	// A DM gets the to-do tools (the task board's tools are rooms only).
	e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": "check my mail"}, nil)
	start := daemon.expectStart()
	tools := "/api/daemon/turns/" + start.TurnID + "/tools"
	res := e.raw("GET", tools, token, "")
	body, _ := io.ReadAll(res.Body)
	for _, name := range []string{"todo_add", "todo_list", "todo_done"} {
		if !strings.Contains(string(body), `"`+name+`"`) {
			t.Fatalf("no %s in %s", name, body)
		}
	}
	call := func(name, args string) string {
		res := e.raw("POST", tools+"/"+name, token, args)
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	if out := call("todo_add", `{"title":"  "}`); !strings.Contains(out, `"error"`) {
		t.Fatalf("empty title accepted: %s", out)
	}
	if out := call("todo_list", `{}`); !strings.Contains(out, "no open to-dos") {
		t.Fatalf("empty list: %s", out)
	}
	out := call("todo_add", `{"title":"Pay the GCP bill","detail":"wollendance-web is about to be suspended"}`)
	if !strings.Contains(out, "Added todo_") || !strings.Contains(out, "Pay the GCP bill") {
		t.Fatalf("add: %s", out)
	}
	// The same thing again, in other case and spacing, adds nothing.
	if out := call("todo_add", `{"title":"pay the  GCP bill"}`); !strings.Contains(out, "Already on the owner's list") {
		t.Fatalf("repeat added: %s", out)
	}
	if out := call("todo_add", `{"title":"Reply to May Hao"}`); !strings.Contains(out, "Added todo_") {
		t.Fatalf("second add: %s", out)
	}

	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Two things need you."})
	msgs := e.waitMessage(dm.ID, func(ms []store.Message) bool { return len(ms) == 2 && ms[1].Status == store.StatusComplete })
	reply := msgs[1]
	if len(reply.Cards) != 2 || reply.Cards[0].Kind != store.CardTodo || reply.Cards[0].Title != "Pay the GCP bill" ||
		reply.Cards[0].Summary != "wollendance-web is about to be suspended" || reply.Cards[0].TodoID == "" {
		t.Fatalf("cards %+v", reply.Cards)
	}
	if text := reply.CardsText(); !strings.Contains(text, "[To-do for the owner] Pay the GCP bill") {
		t.Fatalf("cards text %q", text)
	}

	var todos []store.Todo
	e.do("GET", "/api/todos", nil, &todos)
	if len(todos) != 2 || todos[0].Title != "Reply to May Hao" || todos[1].Status != store.TodoOpen ||
		todos[1].AgentID != ada.ID || todos[1].RoomID != dm.ID || todos[1].MessageID != reply.ID {
		t.Fatalf("todos %+v", todos)
	}
	gcp, may := todos[1], todos[0]

	// The owner ticks one off, and can reopen it.
	var got store.Todo
	if code := e.do("PATCH", "/api/todos/"+may.ID, map[string]string{"status": "done"}, &got); code != http.StatusOK ||
		got.Status != store.TodoDone || got.ClosedBy != "owner" || got.ClosedAt == nil {
		t.Fatalf("tick: %d %+v", code, got)
	}
	got = store.Todo{}
	if code := e.do("PATCH", "/api/todos/"+may.ID, map[string]string{"status": "open"}, &got); code != http.StatusOK ||
		got.Status != store.TodoOpen || got.ClosedAt != nil || got.ClosedBy != "" {
		t.Fatalf("reopen: %d %+v", code, got)
	}
	if code := e.do("PATCH", "/api/todos/"+may.ID, map[string]string{"status": "later"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad status: %d", code)
	}
	if code := e.do("PATCH", "/api/todos/todo_nope", map[string]string{"status": "done"}, nil); code != http.StatusNotFound {
		t.Fatalf("unknown to-do: %d", code)
	}

	// A routine run, in a later turn, sees the list and closes one with a
	// note.
	e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": "any news?"}, nil)
	next := daemon.expectStart()
	tools = "/api/daemon/turns/" + next.TurnID + "/tools"
	if out := call("todo_list", `{}`); !strings.Contains(out, gcp.ID) || !strings.Contains(out, "from Ada") {
		t.Fatalf("list: %s", out)
	}
	if out := call("todo_done", `{"id":"`+gcp.ID+`","note":""}`); !strings.Contains(out, `"error"`) {
		t.Fatalf("done without a note: %s", out)
	}
	if out := call("todo_done", `{"id":"`+gcp.ID+`","note":"Google sent a payment receipt"}`); !strings.Contains(out, "Closed "+gcp.ID) {
		t.Fatalf("done: %s", out)
	}
	if out := call("todo_done", `{"id":"`+gcp.ID+`","note":"again"}`); !strings.Contains(out, "already closed") {
		t.Fatalf("done twice: %s", out)
	}
	got, _ = e.store.GetTodo(t.Context(), gcp.ID)
	if got.Status != store.TodoDone || got.ClosedBy != "Ada" || got.Note != "Google sent a payment receipt" {
		t.Fatalf("closed %+v", got)
	}
	// Closed to-dos stay listed for the owner; only open ones for agents.
	e.do("GET", "/api/todos", nil, &todos)
	if len(todos) != 2 {
		t.Fatalf("todos after close %+v", todos)
	}
	if out := call("todo_list", `{}`); strings.Contains(out, gcp.ID) {
		t.Fatalf("closed to-do listed: %s", out)
	}

	// Deleting the agent (and with it its DM) keeps its to-dos.
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: next.TurnID, Text: "Done."})
	e.waitMessage(dm.ID, func(ms []store.Message) bool { return len(ms) == 4 && ms[3].Status == store.StatusComplete })
	if code := e.do("DELETE", "/api/agents/"+ada.ID, nil, nil); code != http.StatusNoContent && code != http.StatusOK {
		t.Fatalf("delete agent: %d", code)
	}
	todos = nil
	e.do("GET", "/api/todos", nil, &todos)
	if len(todos) != 2 || todos[0].RoomID != "" || todos[0].AgentID != "" {
		t.Fatalf("todos after deleting the agent %+v", todos)
	}
}
