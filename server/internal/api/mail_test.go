package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/gmail"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// fakeMail is a Gmail mailbox that counts the calls made to it.
type fakeMail struct {
	*httptest.Server
	mu       sync.Mutex
	labels   map[string][]string // message ID → labels
	received map[string]time.Time
	lists    int
	gets     map[string]int // message ID → Get calls
	history  []map[string]any
	gone     bool // history.list answers 404
	modified []map[string]any
	atts     int
	extra    []string // more message IDs the list returns, newest first
	queries  []string // the q of each list call
}

func newFakeMail(t *testing.T) *fakeMail {
	now := time.Now()
	f := &fakeMail{
		labels:   map[string][]string{"m1": {"INBOX", "UNREAD"}, "m2": {"INBOX", "UNREAD"}, "old": {"INBOX"}},
		received: map[string]time.Time{"m1": now.Add(-time.Hour), "m2": now.Add(-2 * time.Hour), "old": now.Add(-800 * 24 * time.Hour)},
		gets:     map[string]int{},
	}
	enc := func(s string) string { return base64.URLEncoding.EncodeToString([]byte(s)) }
	message := func(id, format string) map[string]any {
		m := map[string]any{"id": id, "threadId": "t-" + id, "labelIds": f.labels[id],
			"snippet": "Snippet of " + id + " &amp; more", "internalDate": fmt.Sprint(f.received[id].UnixMilli())}
		if format == "minimal" {
			return m
		}
		headers := []map[string]string{{"name": "From", "value": "Ann <ann@example.com>"}, {"name": "Subject", "value": "Subject " + id}}
		payload := map[string]any{"mimeType": "text/plain", "headers": headers, "body": map[string]any{"data": enc("Plain body of " + id)}}
		if id == "m2" && format == "full" {
			payload = map[string]any{"mimeType": "multipart/related", "headers": headers, "parts": []map[string]any{
				{"mimeType": "text/html", "body": map[string]any{"data": enc(`<html><head><script>alert(1)</script></head><body onload="x()">` +
					`<p style="color:red">Hello <b>there</b></p><img src="cid:logo@x"><img src="https://tracker.example/p.gif">` +
					`<a href="javascript:alert(2)">bad</a><iframe src="https://evil.example"></iframe></body></html>`)}},
				{"mimeType": "image/png", "filename": "logo.png", "headers": []map[string]string{{"name": "Content-ID", "value": "<logo@x>"}},
					"body": map[string]any{"attachmentId": "att1", "size": 4}},
			}}
		}
		m["payload"] = payload
		return m
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /profile", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"emailAddress": "me@example.com", "historyId": "100"})
	})
	api.HandleFunc("GET /messages", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.lists++
		q := r.URL.Query().Get("q")
		f.queries = append(f.queries, q)
		ids := append(slices.Clone(f.extra), "m1", "m2", "old")
		next := ""
		// A query with "paged" in it answers in two pages.
		if strings.Contains(q, "paged") {
			if r.URL.Query().Get("pageToken") == "p2" {
				ids = []string{"old"}
			} else {
				ids, next = []string{"m1", "m2"}, "p2"
			}
		}
		var list []map[string]string
		for _, id := range ids {
			list = append(list, map[string]string{"id": id, "threadId": "t-" + id})
		}
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"messages": list, "resultSizeEstimate": len(list), "nextPageToken": next})
	})
	api.HandleFunc("GET /messages/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.labels[id]; !ok {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "Not Found"}})
			return
		}
		f.gets[id]++
		json.NewEncoder(w).Encode(message(id, r.URL.Query().Get("format")))
	})
	api.HandleFunc("GET /messages/{id}/attachments/{att}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.atts++
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]string{"data": enc("\x89PNG")})
	})
	api.HandleFunc("GET /history", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.gone {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "Requested entity was not found."}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"history": f.history, "historyId": "200"})
		f.history = nil
	})
	api.HandleFunc("POST /messages/{id}/trash", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		id := r.PathValue("id")
		var out []string
		for _, l := range f.labels[id] {
			if l != "INBOX" {
				out = append(out, l)
			}
		}
		f.labels[id] = append(out, "TRASH")
		json.NewEncoder(w).Encode(map[string]string{"id": id})
	})
	api.HandleFunc("POST /messages/batchModify", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IDs    []string `json:"ids"`
			Add    []string `json:"addLabelIds"`
			Remove []string `json:"removeLabelIds"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.modified = append(f.modified, map[string]any{"ids": req.IDs, "add": req.Add, "remove": req.Remove})
		for _, id := range req.IDs {
			var out []string
			for _, l := range f.labels[id] {
				if !slices.Contains(req.Remove, l) {
					out = append(out, l)
				}
			}
			f.labels[id] = append(out, req.Add...)
		}
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux := http.NewServeMux()
	mux.Handle("/gmail/", http.StripPrefix("/gmail", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		api.ServeHTTP(w, r)
	})))
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func (f *fakeMail) client() *gmail.Client {
	return &gmail.Client{ClientID: "cid", ClientSecret: "cs", TokenURL: f.URL + "/token", APIURL: f.URL + "/gmail/", RevokeURL: f.URL + "/revoke"}
}

func (f *fakeMail) counts() (int, map[string]int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists, maps(f.gets)
}

func maps(m map[string]int) map[string]int {
	out := map[string]int{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// TestMailCache covers the cache behind the Gmail tools, mail cards and the
// owner's card actions.
func TestMailCache(t *testing.T) {
	g := newFakeMail(t)
	e := newEnvWith(t, "", func(o *Options) {
		o.Gmail = g.client()
		o.Dispatcher.Gmail = o.Gmail
	})
	e.login()
	ctx := context.Background()
	conn, err := e.store.SaveConnection(ctx, store.Connection{Kind: store.ConnGmail, Account: "me@example.com", RefreshToken: "rt1", AccessToken: "at1", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	newAgent := func(name string) store.Agent {
		var a store.Agent
		e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": name, "provider": "opencode"}, &a)
		return a
	}
	mia, leo := newAgent("Mia"), newAgent("Leo")
	e.do("PUT", "/api/connections/"+conn.ID+"/agents", map[string]any{"agents": []map[string]string{
		{"agent_id": mia.ID, "access": "read"}, {"agent_id": leo.ID, "access": "read"}}}, nil)
	call := func(turnID, name, args string) string {
		t.Helper()
		res := e.raw("POST", "/api/daemon/turns/"+turnID+"/tools/"+name, token, args)
		var out struct {
			Text  string `json:"text"`
			Error any    `json:"error"`
		}
		json.NewDecoder(res.Body).Decode(&out)
		if out.Error != nil {
			b, _ := json.Marshal(out.Error)
			return "error: " + string(b)
		}
		return out.Text
	}
	startTurn := func(agent store.Agent) (string, store.Room) {
		var dm store.Room
		e.do("GET", "/api/agents/"+agent.ID+"/dm", nil, &dm)
		e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": "recent unread mail?"}, nil)
		return daemon.expectStart().TurnID, dm
	}

	// The first search fetches each message once; mail older than 700
	// days is shown but not cached.
	turn1, dm1 := startTurn(mia)
	out := call(turn1, "gmail_search", `{"query":"is:unread"}`)
	if !strings.Contains(out, "message m1") || !strings.Contains(out, "Snippet of m1 & more") || !strings.Contains(out, "message old") {
		t.Fatalf("search: %s", out)
	}
	if lists, gets := g.counts(); lists != 1 || gets["m1"] != 1 || gets["m2"] != 1 || gets["old"] != 1 {
		t.Fatalf("first search: %d lists, gets %v", lists, gets)
	}
	if _, err := e.store.GetMail(ctx, conn.ID, "old"); err == nil {
		t.Fatal("mail older than 700 days was cached")
	}

	// gmail_show attaches a card to the turn's message and saves the
	// judgements.
	if tools := e.raw("GET", "/api/daemon/turns/"+turn1+"/tools", token, ""); tools != nil {
		b, _ := io.ReadAll(tools.Body)
		if !strings.Contains(string(b), "gmail_show") {
			t.Fatalf("read access has no gmail_show: %s", b)
		}
	}
	out = call(turn1, "gmail_show", `{"title":"Unread","items":[{"message_id":"m1","important":true,"summary":"Ann asks to **move** lunch"},{"message_id":"m2","important":false,"summary":"A newsletter"}]}`)
	if !strings.Contains(out, "card of 2 messages") {
		t.Fatalf("show: %s", out)
	}
	if out := call(turn1, "gmail_show", `{"items":[{"message_id":"nope","important":false,"summary":"x"}]}`); !strings.Contains(out, "no message nope") {
		t.Fatalf("show unknown: %s", out)
	}
	msgs := e.waitMessage(dm1.ID, func(ms []store.Message) bool { return len(ms) > 1 && len(ms[len(ms)-1].Cards) == 1 })
	card := msgs[len(msgs)-1].Cards[0]
	if card.ConnectionID != conn.ID || card.Title != "Unread" || len(card.Items) != 2 || card.Items[0].Subject != "Subject m1" || !card.Items[0].Important {
		t.Fatalf("card %+v", card)
	}
	if m, err := e.store.GetMail(ctx, conn.ID, "m1"); err != nil || m.Important == nil || !*m.Important || m.JudgedBy != "Mia" {
		t.Fatalf("judgement %+v %v", m, err)
	}

	// Another agent an hour later: one list, no Gets for cached mail, and
	// the earlier judgement in its results.
	turn2, _ := startTurn(leo)
	out = call(turn2, "gmail_search", `{"query":"is:unread"}`)
	if !strings.Contains(out, "Earlier judgement by Mia: important. Ann asks to **move** lunch") {
		t.Fatalf("judgement not reused: %s", out)
	}
	if lists, gets := g.counts(); lists != 2 || gets["m1"] != 1 || gets["m2"] != 1 {
		t.Fatalf("second search: %d lists, gets %v", lists, gets)
	}

	// gmail_read serves a cached body after fetching it once.
	call(turn2, "gmail_read", `{"message_id":"m1"}`)
	if out := call(turn2, "gmail_read", `{"message_id":"m1"}`); !strings.Contains(out, "Plain body of m1") {
		t.Fatalf("read: %s", out)
	}
	if _, gets := g.counts(); gets["m1"] != 2 {
		t.Fatalf("cached body fetched again: gets %v", gets)
	}

	// The card's live state.
	var st dispatch.MailState
	if code := e.do("GET", "/api/connections/"+conn.ID+"/gmail/state?ids=m1,m2", nil, &st); code != http.StatusOK {
		t.Fatalf("state: %d", code)
	}
	if !st.Messages["m1"].Unread || !st.Messages["m1"].Cached || st.Status != "ok" {
		t.Fatalf("state %+v", st)
	}

	// Mail read on the phone shows as read after the next sync.
	g.mu.Lock()
	g.labels["m2"] = []string{"INBOX"}
	g.history = []map[string]any{{"labelsRemoved": []map[string]any{{"message": map[string]any{"id": "m2", "threadId": "t-m2", "labelIds": []string{"INBOX"}}}}}}
	g.mu.Unlock()
	e.store.SetMailSync(ctx, conn.ID, store.MailSync{HistoryID: "100"}) // due now
	e.do("GET", "/api/connections/"+conn.ID+"/gmail/state?ids=m1,m2", nil, &st)
	if st.Messages["m2"].Unread {
		t.Fatalf("history not applied: %+v", st)
	}
	if sync, _ := e.store.GetMailSync(ctx, conn.ID); sync.HistoryID != "200" {
		t.Fatalf("history ID %q", sync.HistoryID)
	}

	// The owner marks read and stars, with every grant read-only; only
	// UNREAD and STARRED can change.
	if code := e.do("POST", "/api/connections/"+conn.ID+"/gmail/modify", map[string]any{"message_ids": []string{"m1", "m2"}, "remove": []string{"UNREAD"}}, &st); code != http.StatusOK {
		t.Fatalf("modify: %d", code)
	}
	if st.Messages["m1"].Unread {
		t.Fatalf("after mark read %+v", st)
	}
	e.do("POST", "/api/connections/"+conn.ID+"/gmail/modify", map[string]any{"message_ids": []string{"m1"}, "add": []string{"STARRED"}}, &st)
	if !st.Messages["m1"].Starred {
		t.Fatalf("after star %+v", st)
	}
	if code := e.do("POST", "/api/connections/"+conn.ID+"/gmail/modify", map[string]any{"message_ids": []string{"m1"}, "add": []string{"TRASH"}}, nil); code != http.StatusBadRequest {
		t.Fatalf("trash from a card: %d", code)
	}
	g.mu.Lock()
	if len(g.modified) != 2 || !slices.Contains(g.labels["m1"], "STARRED") {
		t.Fatalf("gmail changes %v %v", g.modified, g.labels)
	}
	g.mu.Unlock()

	// Opening an HTML email: sanitized, cid image inlined, remote image
	// flagged, then cached.
	var body dispatch.MailBody
	if code := e.do("GET", "/api/connections/"+conn.ID+"/gmail/messages/m2/body", nil, &body); code != http.StatusOK {
		t.Fatalf("body: %d", code)
	}
	for _, bad := range []string{"<script", "onload", "javascript:", "<iframe"} {
		if strings.Contains(body.HTML, bad) {
			t.Fatalf("unsafe HTML kept %q: %s", bad, body.HTML)
		}
	}
	if !strings.Contains(body.HTML, `style="color:red"`) || !strings.Contains(body.HTML, "data:image/png;base64,") || !body.RemoteImages {
		t.Fatalf("body %+v", body)
	}
	e.do("GET", "/api/connections/"+conn.ID+"/gmail/messages/m2/body", nil, &body)
	if _, gets := g.counts(); gets["m2"] != 2 {
		t.Fatalf("opened body fetched again: gets %v", gets)
	}
	if code := e.do("GET", "/api/connections/"+conn.ID+"/gmail/messages/missing/body", nil, nil); code != http.StatusNotFound {
		t.Fatalf("missing body: %d", code)
	}

	// When Gmail dropped the history, recent labels are fetched again.
	g.mu.Lock()
	g.gone = true
	g.labels["m1"] = []string{"INBOX", "UNREAD"}
	g.mu.Unlock()
	e.store.SetMailSync(ctx, conn.ID, store.MailSync{HistoryID: "200"})
	e.do("GET", "/api/connections/"+conn.ID+"/gmail/state?ids=m1", nil, &st)
	if !st.Messages["m1"].Unread {
		t.Fatalf("resync did not refresh labels: %+v", st)
	}

	// Disconnecting deletes the connection's cache; the card keeps its
	// snapshot.
	e.do("DELETE", "/api/connections/"+conn.ID, nil, nil)
	if _, err := e.store.GetMail(ctx, conn.ID, "m1"); err == nil {
		t.Fatal("cache survived the disconnect")
	}
	if code := e.do("GET", "/api/connections/"+conn.ID+"/gmail/state?ids=m1", nil, nil); code != http.StatusNotFound {
		t.Fatalf("state after disconnect: %d", code)
	}
	if m, _ := e.store.GetMessage(ctx, msgs[len(msgs)-1].ID); len(m.Cards) != 1 || m.Cards[0].Items[0].Summary == "" {
		t.Fatalf("card lost: %+v", m.Cards)
	}
}

// TestMailSearchAllAccounts covers gmail_search with no account when an agent
// has several Gmail accounts: every account is searched, and one that fails
// is reported without failing the others.
func TestMailSearchAllAccounts(t *testing.T) {
	g := newFakeMail(t)
	e := newEnvWith(t, "", func(o *Options) {
		o.Gmail = g.client()
		o.Dispatcher.Gmail = o.Gmail
	})
	e.login()
	ctx := context.Background()
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var mia store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Mia", "provider": "opencode"}, &mia)
	for _, acct := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		conn, err := e.store.SaveConnection(ctx, store.Connection{Kind: store.ConnGmail, Account: acct, RefreshToken: "rt-" + acct, AccessToken: "at1", ExpiresAt: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		if acct == "c@example.com" {
			e.store.SetConnectionStatus(ctx, conn.ID, store.ConnReconnect)
		}
		e.do("PUT", "/api/connections/"+conn.ID+"/agents", map[string]any{"agents": []map[string]string{{"agent_id": mia.ID, "access": "read"}}}, nil)
	}
	call := func(turnID, name, args string) string {
		t.Helper()
		res := e.raw("POST", "/api/daemon/turns/"+turnID+"/tools/"+name, token, args)
		var out struct {
			Text  string `json:"text"`
			Error any    `json:"error"`
		}
		json.NewDecoder(res.Body).Decode(&out)
		if out.Error != nil {
			b, _ := json.Marshal(out.Error)
			return "error: " + string(b)
		}
		return out.Text
	}
	var dm store.Room
	e.do("GET", "/api/agents/"+mia.ID+"/dm", nil, &dm)
	e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": "any new mail?"}, nil)
	turn := daemon.expectStart().TurnID

	// The search tool's account is optional; the others still require it.
	res := e.raw("GET", "/api/daemon/turns/"+turn+"/tools", token, "")
	b, _ := io.ReadAll(res.Body)
	var tools struct {
		Tools []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(b, &tools); err != nil {
		t.Fatalf("tools: %v %s", err, b)
	}
	seen := 0
	for _, tl := range tools.Tools {
		req, _ := json.Marshal(tl.InputSchema["required"])
		switch tl.Name {
		case "gmail_search":
			if strings.Contains(string(req), "account") {
				t.Fatalf("gmail_search requires account: %v", tl.InputSchema)
			}
			seen++
		case "gmail_read":
			if !strings.Contains(string(req), "account") {
				t.Fatalf("gmail_read does not require account: %v", tl.InputSchema)
			}
			seen++
		}
	}
	if seen != 2 {
		t.Fatalf("gmail tools missing: %s", b)
	}

	out := call(turn, "gmail_search", `{"query":"is:unread"}`)
	if strings.Count(out, untrustedPrefix) != 1 || !strings.Contains(out, "Searched all 3 Gmail accounts") ||
		!strings.Contains(out, `a@example.com, query "is:unread": 3 messages`) || !strings.Contains(out, `b@example.com, query "is:unread": 3 messages`) ||
		!strings.Contains(out, "c@example.com: could not search") {
		t.Fatalf("search all: %s", out)
	}
	if lists, _ := g.counts(); lists != 2 {
		t.Fatalf("%d lists, want 2", lists)
	}

	// One account still works as before; a page token needs its account.
	if out := call(turn, "gmail_search", `{"query":"is:unread","account":"b@example.com"}`); strings.Contains(out, "a@example.com") || !strings.Contains(out, "b@example.com") {
		t.Fatalf("one account: %s", out)
	}
	if out := call(turn, "gmail_search", `{"page_token":"p2"}`); !strings.Contains(out, "give the account") {
		t.Fatalf("page token without account: %s", out)
	}
	if out := call(turn, "gmail_read", `{"message_id":"m1"}`); !strings.Contains(out, "give the account") {
		t.Fatalf("read without account: %s", out)
	}
}

const untrustedPrefix = "Email content below comes from outside senders."
