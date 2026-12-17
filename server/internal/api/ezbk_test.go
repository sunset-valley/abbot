package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// fakeEzbk is an ezBookkeeping MCP endpoint that answers in an event stream.
type fakeEzbk struct {
	*httptest.Server
	mu    sync.Mutex
	token string
	calls []string // "name args"
}

func newFakeEzbk(t *testing.T) *fakeEzbk {
	f := &fakeEzbk{token: "good"}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+f.token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     *int            `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "s1")
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}}
		case "tools/list":
			if r.Header.Get("Mcp-Session-Id") != "s1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			result = map[string]any{"tools": []map[string]any{
				{"name": "query_all_accounts", "description": "List accounts.", "inputSchema": map[string]any{"type": "object"}},
				{"name": "add_transaction", "description": "Add a transaction.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"amount": map[string]any{"type": "string"}}}},
			}}
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			json.Unmarshal(req.Params, &p)
			f.calls = append(f.calls, p.Name+" "+string(p.Arguments))
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": "done: " + p.Name}}}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
	}))
	t.Cleanup(f.Close)
	return f
}

func TestEzbkConnection(t *testing.T) {
	ez := newFakeEzbk(t)
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var mia store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Mia", "provider": "opencode"}, &mia)
	var dm store.Room
	e.do("GET", "/api/agents/"+mia.ID+"/dm", nil, &dm)

	url := ez.URL + "/mcp"
	if code := e.do("POST", "/api/connections/ezbk", map[string]string{"url": "ftp://x", "token": "good"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad url: %d", code)
	}
	var errOut struct {
		Error struct{ Code string } `json:"error"`
	}
	if code := e.do("POST", "/api/connections/ezbk", map[string]string{"url": url, "token": "nope"}, &errOut); code != http.StatusBadRequest || errOut.Error.Code != "TOKEN_REFUSED" {
		t.Fatalf("refused token: %d %+v", code, errOut)
	}
	var conn store.Connection
	if code := e.do("POST", "/api/connections/ezbk", map[string]string{"url": url, "token": "Bearer good"}, &conn); code != http.StatusCreated || conn.Kind != store.ConnEzbk || conn.Account != url {
		t.Fatalf("connect: %d %+v", code, conn)
	}
	var list struct {
		Connections []json.RawMessage `json:"connections"`
	}
	e.do("GET", "/api/connections", nil, &list)
	if len(list.Connections) != 1 || strings.Contains(string(list.Connections[0]), "good") {
		t.Fatalf("list leaks the token or misses it: %s", list.Connections)
	}

	turnTools := func(turnID string) string {
		res := e.raw("GET", "/api/daemon/turns/"+turnID+"/tools", token, "")
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	call := func(turnID, name, args string) string {
		res := e.raw("POST", "/api/daemon/turns/"+turnID+"/tools/"+name, token, args)
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	turn := func(body string) string {
		e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": body}, nil)
		return daemon.expectStart().TurnID
	}
	finish := func(turnID string) {
		daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: turnID, Text: "ok"})
	}

	// Not granted: no ezBookkeeping tools.
	t1 := turn("books?")
	if tools := turnTools(t1); strings.Contains(tools, "ezbk_") {
		t.Fatalf("ungranted: %s", tools)
	}
	finish(t1)

	// Any grant gets every tool; reads run at once.
	e.do("PUT", "/api/connections/"+conn.ID+"/agents", map[string]any{"agents": []map[string]string{{"agent_id": mia.ID, "access": "read"}}}, nil)
	t2 := turn("accounts?")
	tools := turnTools(t2)
	if !strings.Contains(tools, `"ezbk_query_all_accounts"`) || !strings.Contains(tools, "ezbk_add_transaction") || !strings.Contains(tools, "the owner's bookkeeping") {
		t.Fatalf("read tools: %s", tools)
	}
	if out := call(t2, "ezbk_query_all_accounts", `{}`); !strings.Contains(out, "done: query_all_accounts") {
		t.Fatalf("read call: %s", out)
	}
	finish(t2)

	// Writes wait for the owner's approval, with a read grant too.
	t3 := turn("add it")
	tools = turnTools(t3)
	if !strings.Contains(tools, "ezbk_add_transaction") || !strings.Contains(tools, `"owner_summary"`) || !strings.Contains(tools, "only an approval writes") {
		t.Fatalf("write tools: %s", tools)
	}
	adds := func() int {
		ez.mu.Lock()
		defer ez.mu.Unlock()
		return len(ez.calls)
	}
	before := adds()
	if out := call(t3, "ezbk_add_transaction", `{"amount":"5"}`); !strings.Contains(out, "owner_summary") {
		t.Fatalf("no summary: %s", out)
	}
	if out := call(t3, "ezbk_add_transaction", `{"amount":"5","dry_run":true}`); !strings.Contains(out, "done: add_transaction") {
		t.Fatalf("dry run: %s", out)
	}
	if adds() != before+1 {
		t.Fatalf("dry run not forwarded")
	}
	if out := call(t3, "ezbk_add_transaction", `{"amount":"5","owner_summary":"Expense 5 USD · Coffee"}`); !strings.Contains(out, "Waiting for the owner's approval") {
		t.Fatalf("held write: %s", out)
	}
	call(t3, "ezbk_add_transaction", `{"amount":"9","owner_summary":"Expense 9 USD · Lunch"}`)
	if adds() != before+1 {
		t.Fatalf("a held write reached ezBookkeeping")
	}
	finish(t3)
	msgs := e.waitMessage(dm.ID, func(ms []store.Message) bool {
		last := ms[len(ms)-1]
		return last.Status == store.StatusComplete && len(last.Cards) == 2
	})
	reply := msgs[len(msgs)-1]
	coffee, lunch := reply.Cards[0], reply.Cards[1]
	if coffee.Kind != store.CardApproval || coffee.Status != store.ApprovalPending || coffee.Summary != "Expense 5 USD · Coffee" ||
		string(coffee.Args) != `{"amount":"5"}` || coffee.Tool != "add_transaction" {
		t.Fatalf("approval card %+v", coffee)
	}
	decide := func(card string, body map[string]any, out any) int {
		return e.do("POST", "/api/messages/"+reply.ID+"/cards/"+card+"/decide", body, out)
	}
	if code := decide(coffee.ID, map[string]any{}, nil); code != http.StatusBadRequest {
		t.Fatalf("no decision: %d", code)
	}

	// Rejecting tells the agent why and writes nothing.
	var posted store.Message
	if code := decide(lunch.ID, map[string]any{"approve": false, "note": "That was a refund"}, &posted); code != http.StatusCreated {
		t.Fatalf("reject: %d", code)
	}
	if posted.AuthorKind != "owner" || !strings.Contains(posted.Body, "Rejected: Expense 9 USD · Lunch") || !strings.Contains(posted.Body, "That was a refund") {
		t.Fatalf("reject message %q", posted.Body)
	}
	t4 := daemon.expectStart().TurnID
	finish(t4)

	// An edit may change only an argument the card has, keeping its kind.
	for _, bad := range []map[string]any{{"comment": "x"}, {"amount": 5}} {
		if code := decide(coffee.ID, map[string]any{"approve": true, "args": bad}, nil); code != http.StatusBadRequest {
			t.Fatalf("edit %v: %d", bad, code)
		}
	}

	// Approving runs the held call with the owner's edits, without owner_summary.
	if code := decide(coffee.ID, map[string]any{"approve": true, "args": map[string]any{"amount": "6"}}, &posted); code != http.StatusCreated {
		t.Fatalf("approve: %d", code)
	}
	if !strings.Contains(posted.Body, "Approved and recorded: Expense 5 USD · Coffee") || !strings.Contains(posted.Body, "done: add_transaction") ||
		!strings.Contains(posted.Body, "amount: 5 → 6") {
		t.Fatalf("approve message %q", posted.Body)
	}
	ez.mu.Lock()
	last := ez.calls[len(ez.calls)-1]
	ez.mu.Unlock()
	if adds() != before+2 || last != `add_transaction {"amount":"6"}` {
		t.Fatalf("forwarded %q", last)
	}
	if code := decide(coffee.ID, map[string]any{"approve": true}, nil); code != http.StatusConflict {
		t.Fatalf("second decision: %d", code)
	}
	got, _ := e.store.GetMessage(t.Context(), reply.ID)
	if got.Cards[0].Status != store.ApprovalDone || got.Cards[0].Result != "done: add_transaction" || string(got.Cards[0].Args) != `{"amount":"6"}` ||
		got.Cards[1].Status != store.ApprovalRejected || got.Cards[1].Note != "That was a refund" {
		t.Fatalf("decided cards %+v", got.Cards)
	}
	t5 := daemon.expectStart().TurnID

	// A token the server stops taking marks the connection for reconnecting.
	ez.mu.Lock()
	ez.token = "rotated"
	ez.mu.Unlock()
	if out := call(t5, "ezbk_query_all_accounts", `{}`); !strings.Contains(out, "refused the token") {
		t.Fatalf("refused call: %s", out)
	}
	gotConn, _ := e.store.GetConnection(t.Context(), conn.ID)
	if gotConn.Status != store.ConnReconnect {
		t.Fatalf("status %q", gotConn.Status)
	}
	finish(t5)

	// Saving a new token for the same URL keeps the connection and its grants.
	var again store.Connection
	if code := e.do("POST", "/api/connections/ezbk", map[string]string{"url": url, "token": "rotated"}, &again); code != http.StatusCreated || again.ID != conn.ID || again.Status != store.ConnOK {
		t.Fatalf("reconnect: %d %+v", code, again)
	}
	if code := e.do("DELETE", "/api/connections/"+conn.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
}
