package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/files"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

const testPassword = "secret"

type env struct {
	t         *testing.T
	srv       *httptest.Server
	client    *http.Client
	store     *store.Store
	lastToken string // token of the most recently paired computer
	filesDir  string // root of room folders
	dispatch  *dispatch.Dispatcher
}

func newEnv(t *testing.T, webDir string) *env {
	t.Helper()
	return newEnvWith(t, webDir, nil)
}

// newEnvWith is newEnv with a hook to change the options and dispatcher.
func newEnvWith(t *testing.T, webDir string, setup func(*Options)) *env {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := hub.New()
	filesDir := t.TempDir()
	d := dispatch.New(st, h, logger)
	opts := Options{
		Store: st, Hub: h, Dispatcher: d, Files: files.New(filesDir),
		OwnerPassword: testPassword, WebDir: webDir, Logger: logger,
	}
	if setup != nil {
		setup(&opts)
	}
	handler := New(opts)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return &env{t: t, srv: srv, client: &http.Client{Jar: jar}, store: st, filesDir: filesDir, dispatch: d}
}

// do sends a JSON request and decodes a JSON response into out (if non-nil),
// returning the status code.
func (e *env) do(method, path string, body any, out any) int {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, r)
	req.Header.Set("Content-Type", "application/json")
	res, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func (e *env) login() {
	e.t.Helper()
	if code := e.do("POST", "/api/session", map[string]string{"password": testPassword}, nil); code != http.StatusOK {
		e.t.Fatalf("login: %d", code)
	}
}

func TestHealthzAndUnknownAPI(t *testing.T) {
	e := newEnv(t, "")
	var body map[string]string
	if code := e.do("GET", "/healthz", nil, &body); code != 200 || body["status"] != "ok" {
		t.Fatalf("healthz %d %v", code, body)
	}
	var errBody struct {
		Error struct{ Code string } `json:"error"`
	}
	e.login()
	if code := e.do("GET", "/api/nope", nil, &errBody); code != 404 || errBody.Error.Code != "NOT_FOUND" {
		t.Fatalf("unknown api: %d %+v", code, errBody)
	}
}

func TestOwnerAuth(t *testing.T) {
	e := newEnv(t, "")
	if code := e.do("GET", "/api/rooms", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated rooms: %d", code)
	}
	if code := e.do("POST", "/api/session", map[string]string{"password": "wrong"}, nil); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	e.login()
	if code := e.do("GET", "/api/rooms", nil, nil); code != http.StatusOK {
		t.Fatalf("rooms after login: %d", code)
	}
	e.do("DELETE", "/api/session", nil, nil)
	if code := e.do("GET", "/api/rooms", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("rooms after logout: %d", code)
	}
}

func TestSPAFallsBackToIndex(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>app</p>"), 0o644)
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "assets", "a.js"), []byte("js"), 0o644)
	e := newEnv(t, dir)

	res, _ := http.Get(e.srv.URL + "/rooms/123")
	b, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(b), "app") {
		t.Fatalf("client route did not get index.html: %s", b)
	}
	res, _ = http.Get(e.srv.URL + "/assets/a.js")
	b, _ = io.ReadAll(res.Body)
	if string(b) != "js" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset served wrong: %q %q", b, res.Header.Get("Cache-Control"))
	}
}

// fakeDaemon is a botd stand-in on a real WebSocket.
type fakeDaemon struct {
	t    *testing.T
	conn *websocket.Conn
}

func (e *env) pairAndConnect() (string, *fakeDaemon) {
	e.t.Helper()
	var code struct{ Code string }
	e.do("POST", "/api/computers/pairing-codes", nil, &code)
	var paired struct {
		ComputerID string `json:"computer_id"`
		Token      string `json:"token"`
	}
	// Pairing needs no owner session; use a fresh client to prove it.
	b, _ := json.Marshal(map[string]string{"code": strings.ToLower(code.Code), "name": "mini"})
	res, err := http.Post(e.srv.URL+"/api/daemon/pair", "application/json", bytes.NewReader(b))
	if err != nil || res.StatusCode != http.StatusCreated {
		e.t.Fatalf("pair: %v %d", err, res.StatusCode)
	}
	json.NewDecoder(res.Body).Decode(&paired)
	e.lastToken = paired.Token

	// A code is single-use.
	res, _ = http.Post(e.srv.URL+"/api/daemon/pair", "application/json", bytes.NewReader(b))
	if res.StatusCode != http.StatusUnauthorized {
		e.t.Fatalf("reused pairing code: %d", res.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/api/daemon/connect"
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + paired.Token}}})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { conn.Close(websocket.StatusNormalClosure, "") })
	d := &fakeDaemon{t: e.t, conn: conn}
	d.send(protocol.TypeHello, protocol.Hello{Version: "test", Providers: []protocol.ProviderStatus{{Name: "opencode", Installed: true, LoggedIn: true}}})
	return paired.ComputerID, d
}

func (d *fakeDaemon) send(typ string, data any) {
	d.t.Helper()
	frame, _ := protocol.Encode(typ, data)
	if err := d.conn.Write(context.Background(), websocket.MessageText, frame); err != nil {
		d.t.Fatal(err)
	}
}

func (d *fakeDaemon) expectStart() protocol.TurnStart {
	d.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := d.conn.Read(ctx)
	if err != nil {
		d.t.Fatal(err)
	}
	var env protocol.Envelope
	json.Unmarshal(data, &env)
	if env.Type != protocol.TypeTurnStart {
		d.t.Fatalf("got %s, want turn.start", env.Type)
	}
	var s protocol.TurnStart
	json.Unmarshal(env.Data, &s)
	return s
}

// expectNothing fails if botd is sent a frame within a short wait. A read
// that times out closes the WebSocket, so call it last.
func (d *fakeDaemon) expectNothing() {
	d.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, data, err := d.conn.Read(ctx); err == nil {
		d.t.Fatalf("unexpected frame %s", data)
	}
}

func (e *env) waitMessage(roomID string, ok func([]store.Message) bool) []store.Message {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var msgs []store.Message
		e.do("GET", "/api/rooms/"+roomID+"/messages", nil, &msgs)
		if ok(msgs) {
			return msgs
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("condition not met; messages: %+v", msgs)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPostMessageFiles(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Plans"}, &room)

	// Files sent with a message must be room files; a message may be only files.
	if code := e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]any{"files": []string{"uploads/nope.png"}}, nil); code != http.StatusBadRequest {
		t.Fatalf("missing file: %d", code)
	}
	if _, err := files.New(e.filesDir).Write(room.ID, "uploads/pic.png", strings.NewReader("png")); err != nil {
		t.Fatal(err)
	}
	var withFile store.Message
	if code := e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]any{"files": []string{"uploads/pic.png"}}, &withFile); code != http.StatusCreated || len(withFile.Files) != 1 || withFile.Body != "" {
		t.Fatalf("files only: %d %+v", code, withFile)
	}
}

func TestTurnLoop(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()

	var computers []computerView
	e.do("GET", "/api/computers", nil, &computers)
	if len(computers) != 1 || !computers[0].Online || len(computers[0].Providers) != 1 {
		t.Fatalf("computers: %+v", computers)
	}

	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Plans"}, &room)
	var agent store.Agent
	if code := e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &agent); code != 201 {
		t.Fatalf("create agent: %d", code)
	}
	if code := e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "ada", "provider": "opencode"}, nil); code != http.StatusConflict {
		t.Fatalf("duplicate name: %d", code)
	}
	// Before any agent joins, a message wakes no one.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "just a note"}, nil)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+agent.ID, nil, nil)

	// First turn: fresh session, full history.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@ada hello"}, nil)
	start := daemon.expectStart()
	if start.Session != "" || start.Agent.Provider != "opencode" || !strings.Contains(start.Prompt, "just a note") || !strings.Contains(start.Prompt, "@ada hello") {
		t.Fatalf("first start: %+v", start)
	}
	daemon.send(protocol.TypeTurnSession, protocol.TurnSession{TurnID: start.TurnID, Session: "conv-1"})
	daemon.send(protocol.TypeTurnText, protocol.TurnText{TurnID: start.TurnID, Delta: "Hi "})
	daemon.send(protocol.TypeTurnText, protocol.TurnText{TurnID: start.TurnID, Delta: "there"})
	e.waitMessage(room.ID, func(m []store.Message) bool {
		return len(m) == 3 && m[2].Body == "Hi there" && m[2].Status == "streaming"
	})
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Hi there!"})
	e.waitMessage(room.ID, func(m []store.Message) bool { return m[2].Status == "complete" && m[2].Body == "Hi there!" })

	// Second turn resumes the session with only the new message.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@Ada again"}, nil)
	start = daemon.expectStart()
	if start.Session != "conv-1" || strings.Contains(start.Prompt, "just a note") || !strings.Contains(start.Prompt, "@Ada again") {
		t.Fatalf("second start: %+v", start)
	}

	// A mention while busy queues one more turn after this one.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@ada and this"}, nil)
	daemon.send(protocol.TypeTurnFailed, protocol.TurnFailed{TurnID: start.TurnID, Code: "provider_error", Message: "boom"})
	next := daemon.expectStart()
	if !strings.Contains(next.Prompt, "@Ada again") || !strings.Contains(next.Prompt, "@ada and this") {
		t.Fatalf("queued turn should resend unseen messages: %q", next.Prompt)
	}

	// Cancel goes to the daemon, which confirms.
	if code := e.do("POST", "/api/turns/"+next.TurnID+"/cancel", nil, nil); code != http.StatusAccepted {
		t.Fatalf("cancel: %d", code)
	}
	daemon.send(protocol.TypeTurnFailed, protocol.TurnFailed{TurnID: next.TurnID, Code: protocol.CodeCancelled})
	msgs := e.waitMessage(room.ID, func(m []store.Message) bool { return m[len(m)-1].Status == "cancelled" })
	var failed *store.Message
	for i := range msgs {
		if msgs[i].Status == "failed" {
			failed = &msgs[i]
		}
	}
	if failed == nil || failed.Error != "boom" {
		t.Fatalf("failed turn not recorded: %+v", msgs)
	}

	// Offline computer: the turn fails at once.
	daemon.conn.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.do("GET", "/api/computers", nil, &computers)
		if !computers[0].Online || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@ada you there?"}, nil)
	e.waitMessage(room.ID, func(m []store.Message) bool {
		last := m[len(m)-1]
		return last.AuthorKind == "agent" && last.Status == "failed" && strings.Contains(last.Error, "offline")
	})
}

// TestRoomAddressing covers who answers a room message: @name only those
// agents, @all every agent, and no mention every agent that wants to, the
// others passing with NO_REPLY, which stays hidden.
func TestRoomAddressing(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Team"}, &room)
	names := map[string]string{}
	for _, n := range []string{"Ada", "Bo"} {
		var a store.Agent
		e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": n, "provider": "opencode"}, &a)
		e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+a.ID, nil, nil)
		names[a.ID] = n
	}
	starts := func(n int) map[string]protocol.TurnStart {
		t.Helper()
		out := map[string]protocol.TurnStart{}
		for range n {
			s := daemon.expectStart()
			out[s.Agent.Name] = s
		}
		if len(out) != n {
			t.Fatalf("turns started for %v", out)
		}
		return out
	}
	byAgent := func(msgs []store.Message, name string) store.Message {
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].AuthorName == name {
				return msgs[i]
			}
		}
		return store.Message{}
	}

	// No mention: both agents may answer; Ada passes, Bo answers.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "anyone know Go?"}, nil)
	s := starts(2)
	for _, st := range s {
		if !strings.Contains(st.Prompt, "NO_REPLY") {
			t.Fatalf("optional turn prompt lacks NO_REPLY: %q", st.Prompt)
		}
	}
	daemon.send(protocol.TypeTurnText, protocol.TurnText{TurnID: s["Ada"].TurnID, Delta: "NO_"})
	daemon.send(protocol.TypeTurnText, protocol.TurnText{TurnID: s["Bo"].TurnID, Delta: "I do"})
	e.waitMessage(room.ID, func(m []store.Message) bool {
		bo, ada := byAgent(m, "Bo"), byAgent(m, "Ada")
		return bo.Body == "I do" && !bo.Quiet && bo.Status == "streaming" && ada.Body == "NO_" && ada.Quiet
	})
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: s["Ada"].TurnID, Text: "NO_REPLY"})
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: s["Bo"].TurnID, Text: "I do."})
	e.waitMessage(room.ID, func(m []store.Message) bool {
		bo, ada := byAgent(m, "Bo"), byAgent(m, "Ada")
		return bo.Status == "complete" && !bo.Quiet && ada.Status == "complete" && ada.Quiet
	})

	// @all: both must answer, and the pass is not in their history.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@all status?"}, nil)
	s = starts(2)
	for _, st := range s {
		if strings.Contains(st.Prompt, "NO_REPLY") || !strings.Contains(st.Prompt, "@all status?") {
			t.Fatalf("@all prompt: %q", st.Prompt)
		}
	}
	if !strings.Contains(s["Ada"].Prompt, "Bo: I do.") {
		t.Fatalf("Ada should see Bo's answer: %q", s["Ada"].Prompt)
	}
	for _, st := range s {
		daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: st.TurnID, Text: "fine"})
	}
	e.waitMessage(room.ID, func(m []store.Message) bool {
		return byAgent(m, "Ada").Body == "fine" && byAgent(m, "Bo").Body == "fine"
	})

	// @name: only that agent answers.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@bo just you"}, nil)
	s = starts(1)
	if _, ok := s["Bo"]; !ok || strings.Contains(s["Bo"].Prompt, "NO_REPLY") {
		t.Fatalf("mention turn: %+v", s)
	}
	// A note to no one sent with "interrupt" stops no reply in progress: it
	// waits for Bo's turn (no turn.cancel), while Ada takes it up now. An
	// optional reply that streams nothing but a final text is shown.
	daemon.send(protocol.TypeTurnText, protocol.TurnText{TurnID: s["Bo"].TurnID, Delta: "thinking"})
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]any{"body": "fyi, lunch at 1", "interrupt": true}, nil)
	ada := daemon.expectStart()
	if ada.Agent.Name != "Ada" {
		t.Fatalf("want Ada's optional turn, got %+v", ada.Agent)
	}
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: ada.TurnID, Text: "Noted, thanks!"})
	e.waitMessage(room.ID, func(m []store.Message) bool {
		a := byAgent(m, "Ada")
		return a.Body == "Noted, thanks!" && a.Status == "complete" && !a.Quiet
	})
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: s["Bo"].TurnID, Text: "ok"})
	bo := daemon.expectStart()
	if bo.Agent.Name != "Bo" || !strings.Contains(bo.Prompt, "fyi, lunch at 1") {
		t.Fatalf("Bo's queued optional turn: %+v", bo)
	}
	// Bo streams a reply but the done frame carries no text: the streamed
	// body is the reply, and it stays shown.
	daemon.send(protocol.TypeTurnText, protocol.TurnText{TurnID: bo.TurnID, Delta: "Count me in"})
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: bo.TurnID})
	e.waitMessage(room.ID, func(m []store.Message) bool {
		b := byAgent(m, "Bo")
		return b.Body == "Count me in" && b.Status == "complete" && !b.Quiet
	})
	daemon.expectNothing()
}

func TestDaemonRejectsBadToken(t *testing.T) {
	e := newEnv(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/api/daemon/connect"
	_, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer nope"}}})
	if err == nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %v %v", err, res)
	}
}

// raw sends a non-JSON request with optional bearer token.
func (e *env) raw(method, path, token string, body string) *http.Response {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := e.client
	if token != "" {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func TestRoomFiles(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Docs"}, &room)
	base := "/api/rooms/" + room.ID + "/files"

	if res := e.raw("PUT", base+"/content?path=notes/a.md", "", "# Hi"); res.StatusCode != 200 {
		t.Fatalf("upload: %d", res.StatusCode)
	}
	if res := e.raw("PUT", base+"/content?path=../escape", "", "x"); res.StatusCode != 400 {
		t.Fatalf("escape path accepted: %d", res.StatusCode)
	}
	var list []files.File
	e.do("GET", base, nil, &list)
	if len(list) != 1 || list[0].Path != "notes/a.md" || list[0].Size != 4 {
		t.Fatalf("list: %+v", list)
	}
	res := e.raw("GET", base+"/content?path=notes/a.md", "", "")
	b, _ := io.ReadAll(res.Body)
	if string(b) != "# Hi" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download: %q csp=%q", b, res.Header.Get("Content-Security-Policy"))
	}

	// A daemon may touch the room's files only while one of its agents is in it.
	computerID, _ := e.pairAndConnect()
	token := e.lastToken
	if res := e.raw("GET", "/api/daemon/rooms/"+room.ID+"/files", token, ""); res.StatusCode != http.StatusForbidden {
		t.Fatalf("daemon outside room: %d", res.StatusCode)
	}
	var agent store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &agent)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+agent.ID, nil, nil)
	if res := e.raw("PUT", "/api/daemon/rooms/"+room.ID+"/files/content?path=out.txt", token, "agent wrote"); res.StatusCode != 200 {
		t.Fatalf("daemon upload: %d", res.StatusCode)
	}
	if res := e.raw("DELETE", base+"/content?path=notes/a.md", "", ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", res.StatusCode)
	}
	e.do("GET", base, nil, &list)
	if len(list) != 1 || list[0].Path != "out.txt" {
		t.Fatalf("after daemon upload and delete: %+v", list)
	}
}

func TestAgentsMentionEachOther(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Duo"}, &room)
	for _, name := range []string{"Ada", "Bob"} {
		var a store.Agent
		e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": name, "provider": "opencode"}, &a)
		e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+a.ID, nil, nil)
	}
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@ada ask bob"}, nil)

	// Ada and Bob keep mentioning each other; the chain stops at the hop limit.
	turns := 0
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, data, err := daemon.conn.Read(ctx)
		cancel()
		if err != nil {
			break
		}
		var env protocol.Envelope
		json.Unmarshal(data, &env)
		var start protocol.TurnStart
		json.Unmarshal(env.Data, &start)
		turns++
		other := "@bob"
		if start.Agent.Name == "Bob" {
			other = "@ada"
		}
		daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: other + " your turn", Files: []string{"x.md"}})
	}
	if turns != 5 {
		t.Fatalf("got %d turns, want the 5-hop limit", turns)
	}
	msgs := e.waitMessage(room.ID, func(m []store.Message) bool { return len(m) == 6 })
	if len(msgs[1].Files) != 1 || msgs[1].Files[0] != "x.md" {
		t.Fatalf("files not recorded: %+v", msgs[1])
	}
}

func TestAgentBrowser(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	var a store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &a)

	// The fake daemon answers browser requests: open succeeds, the first
	// screenshot has no window, the second returns an image.
	go func() {
		shots := 0
		for {
			_, data, err := daemon.conn.Read(context.Background())
			if err != nil {
				return
			}
			var env protocol.Envelope
			json.Unmarshal(data, &env)
			if env.Type != protocol.TypeBrowser {
				continue
			}
			var m protocol.Browser
			json.Unmarshal(env.Data, &m)
			res := protocol.BrowserDone{RequestID: m.RequestID}
			if m.Action == protocol.BrowserStatus {
				res.NoWindow = shots < 2 // open once a screenshot found the window
			}
			if m.Action == protocol.BrowserScreenshot {
				if m.AgentID != a.ID {
					res.Error = "wrong agent"
				} else if shots++; shots == 1 {
					res.NoWindow = true
				} else {
					res.Image = []byte("JPEG")
				}
			}
			frame, _ := protocol.Encode(protocol.TypeBrowserDone, res)
			daemon.conn.Write(context.Background(), websocket.MessageText, frame)
		}
	}()

	if code := e.do("POST", "/api/computers/"+computerID+"/browser", nil, nil); code != http.StatusNoContent {
		t.Fatalf("open browser: %d", code)
	}
	if code := e.do("GET", "/api/agents/"+a.ID+"/browser/screenshot", nil, nil); code != http.StatusNotFound {
		t.Fatalf("screenshot without a window: %d", code)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/agents/"+a.ID+"/browser/screenshot", nil)
	res, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || string(body) != "JPEG" {
		t.Fatalf("screenshot: %d %q %q", res.StatusCode, res.Header.Get("Content-Type"), body)
	}
}

func TestRoomBrowsers(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	var ada, bo store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &ada)
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Bo", "provider": "opencode"}, &bo)
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "R"}, &room)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+ada.ID, nil, nil)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+bo.ID, nil, nil)

	// Only Ada has a window open.
	go func() {
		for {
			_, data, err := daemon.conn.Read(context.Background())
			if err != nil {
				return
			}
			var env protocol.Envelope
			json.Unmarshal(data, &env)
			if env.Type != protocol.TypeBrowser {
				continue
			}
			var m protocol.Browser
			json.Unmarshal(env.Data, &m)
			res := protocol.BrowserDone{RequestID: m.RequestID, NoWindow: m.Action != protocol.BrowserStatus || m.AgentID != ada.ID}
			frame, _ := protocol.Encode(protocol.TypeBrowserDone, res)
			daemon.conn.Write(context.Background(), websocket.MessageText, frame)
		}
	}()
	var open map[string]bool
	if code := e.do("GET", "/api/rooms/"+room.ID+"/browsers", nil, &open); code != 200 || !open[ada.ID] || open[bo.ID] || len(open) != 2 {
		t.Fatalf("browsers: %d %v", code, open)
	}
}

// TestAgyAgent: agents may run on agy, but the librarian, which runs
// unattended, may not.
func TestAgyAgent(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, _ := e.pairAndConnect()
	var a store.Agent
	if code := e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Gem", "provider": "agy"}, &a); code != 201 || a.Provider != "agy" {
		t.Fatalf("create agy agent: %d %+v", code, a)
	}
	if code := e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Cx", "provider": "codex"}, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown provider: %d", code)
	}
	if code := e.do("PUT", "/api/wiki/librarian", map[string]string{"agent_id": a.ID}, nil); code != http.StatusBadRequest {
		t.Fatalf("agy librarian: %d", code)
	}
}

func TestWikiIngest(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Garden"}, &room)
	var lib store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Lib", "provider": "opencode"}, &lib)

	// Without a librarian nothing starts.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "The tomatoes go in bed 3."}, nil)
	var noted store.Message
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "My bank PIN is 1234"}, &noted)
	if code := e.do("POST", "/api/wiki/ingest", nil, nil); code != http.StatusConflict {
		t.Fatalf("ingest without librarian: %d", code)
	}
	// The owner excludes one message from memory.
	var forgotten store.Message
	if code := e.do("PATCH", "/api/messages/"+noted.ID, map[string]bool{"memory": false}, &forgotten); code != 200 || forgotten.Memory {
		t.Fatalf("exclude message: %d %+v", code, forgotten)
	}
	e.do("PUT", "/api/wiki/librarian", map[string]string{"agent_id": lib.ID}, nil)
	if code := e.do("POST", "/api/wiki/ingest", nil, nil); code != http.StatusAccepted {
		t.Fatalf("ingest: %d", code)
	}
	start := daemon.expectStart()
	if start.Kind != protocol.KindWiki || start.JobID == "" || start.Agent.ID != lib.ID {
		t.Fatalf("wiki start %+v", start)
	}
	if !strings.Contains(start.Prompt, "[#1] owner") || !strings.Contains(start.Prompt, "bed 3") || strings.Contains(start.Prompt, "PIN") {
		t.Fatalf("librarian prompt:\n%s", start.Prompt)
	}

	// The librarian writes through its job; others cannot.
	jobFiles := "/api/daemon/wiki/jobs/" + start.JobID + "/files/content?path="
	if res := e.raw("PUT", jobFiles+"projects/garden.md", token, "# Garden\n\nTomatoes: bed 3 (room \"Garden\", #1)\n"); res.StatusCode != 200 {
		t.Fatalf("librarian write: %d", res.StatusCode)
	}
	e.raw("PUT", jobFiles+"index.md", token, "- [Garden](projects/garden.md): the vegetable garden\n")
	if res := e.raw("PUT", "/api/daemon/wiki/jobs/wjob_00000000000000000000000000000000/files/content?path=x.md", token, "x"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("write to another job: %d", res.StatusCode)
	}
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Added projects/garden.md", Files: []string{"index.md", "projects/garden.md"}})

	var status struct {
		Running bool            `json:"running"`
		Jobs    []store.WikiJob `json:"jobs"`
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e.do("GET", "/api/wiki/status", nil, &status)
		if len(status.Jobs) == 1 && status.Jobs[0].Status == "complete" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status.Running || len(status.Jobs) != 1 || status.Jobs[0].Summary != "Added projects/garden.md" || status.Jobs[0].ToSeq != 2 {
		t.Fatalf("status %+v", status)
	}
	if res := e.raw("PUT", jobFiles+"late.md", token, "x"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("write after the job: %d", res.StatusCode)
	}
	if seq, _ := e.store.WikiCheckpoint(context.Background(), room.ID); seq != 2 {
		t.Fatalf("checkpoint %d", seq)
	}
	// Nothing new: no second job.
	if code := e.do("POST", "/api/wiki/ingest", nil, nil); code != http.StatusConflict {
		t.Fatalf("ingest with nothing new: %d", code)
	}

	// Pages, the read-only copy, owner edits, history and revert.
	var pages []store.WikiPage
	e.do("GET", "/api/wiki", nil, &pages)
	if len(pages) != 2 || pages[1].Path != "projects/garden.md" {
		t.Fatalf("pages %+v", pages)
	}
	res := e.raw("GET", "/api/daemon/wiki/files/content?path=projects/garden.md", token, "")
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), "bed 3") {
		t.Fatalf("daemon read %q", body)
	}
	if res := e.raw("PUT", "/api/daemon/wiki/files/content?path=x.md", token, "x"); res.StatusCode < 400 {
		t.Fatalf("read-only copy accepted a write: %d", res.StatusCode)
	}
	var page store.WikiRevision
	e.do("PUT", "/api/wiki/page?path=projects/garden.md", map[string]string{"body": "# Garden\n\nTomatoes: bed 4.\n"}, &page)
	if page.Author != store.WikiOwner {
		t.Fatalf("owner edit %+v", page)
	}
	var hist []store.WikiRevision
	e.do("GET", "/api/wiki/history?path=projects/garden.md", nil, &hist)
	if len(hist) != 2 || hist[1].Author != store.WikiLibrarian || len(hist[1].Sources) != 1 || hist[1].Sources[0].RoomID != room.ID || hist[1].Sources[0].ToSeq != 2 {
		t.Fatalf("history %+v", hist)
	}
	e.do("POST", "/api/wiki/revisions/"+strconv.FormatInt(hist[1].ID, 10)+"/revert", nil, &page)
	e.do("GET", "/api/wiki/page?path=projects/garden.md", nil, &page)
	if !strings.Contains(page.Body, "bed 3") || !strings.HasPrefix(page.Note, "Reverted") {
		t.Fatalf("after revert %+v", page)
	}
	var hits []store.WikiHit
	e.do("GET", "/api/wiki/search?q=tomatoes+bed", nil, &hits)
	if len(hits) != 1 || hits[0].Path != "projects/garden.md" {
		t.Fatalf("search %+v", hits)
	}

	// Memory is always on: a PATCH cannot turn it off.
	var patched store.Room
	e.do("PATCH", "/api/rooms/"+room.ID, map[string]any{"memory": false}, &patched)
	if !patched.Memory {
		t.Fatalf("memory turned off: %+v", patched)
	}
}

func TestLoginLimiter(t *testing.T) {
	l := newLoginLimiter()
	for i := 0; i < loginPerIP; i++ {
		if !l.allow("1.2.3.4") {
			t.Fatalf("blocked after %d failures", i)
		}
		l.fail("1.2.3.4")
	}
	if l.allow("1.2.3.4") {
		t.Fatal("not blocked after the per-address limit")
	}
	if !l.allow("5.6.7.8") {
		t.Fatal("another address was blocked")
	}
	r := httptest.NewRequest("POST", "/api/session", nil)
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 9.9.9.9")
	if ip := clientIP(r); ip != "9.9.9.9" {
		t.Fatalf("client ip %q, want the proxy's entry", ip)
	}
}

func TestRotateTokenAndActivity(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	oldToken := e.lastToken
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Ops"}, &room)
	var a store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &a)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+a.ID, nil, nil)

	// A turn with a tool and usage shows in the activity log and totals.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@ada find the invoice"}, nil)
	start := daemon.expectStart()
	daemon.send(protocol.TypeTurnTool, protocol.TurnTool{TurnID: start.TurnID, Name: "Read", State: "start"})
	daemon.send(protocol.TypeTurnTool, protocol.TurnTool{TurnID: start.TurnID, Name: "Read", State: "start"})
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "The invoice is in billing/march.pdf", Usage: json.RawMessage(`{"input_tokens":120,"output_tokens":30}`)})
	e.waitMessage(room.ID, func(m []store.Message) bool { return len(m) == 2 && m[1].Status == "complete" })
	var turns []store.TurnRecord
	e.do("GET", "/api/turns?agent_id="+a.ID, nil, &turns)
	if len(turns) != 1 || len(turns[0].Tools) != 1 || turns[0].Tools[0] != "Read" {
		t.Fatalf("turns %+v", turns)
	}
	var usage []store.AgentUsage
	e.do("GET", "/api/usage", nil, &usage)
	if len(usage) != 1 || usage[0].Turns != 1 || usage[0].InputTokens != 120 || usage[0].OutputTokens != 30 {
		t.Fatalf("usage %+v", usage)
	}
	var summary store.UsageSummary
	if code := e.do("GET", "/api/usage/summary?days=30&tz=480", nil, &summary); code != http.StatusOK ||
		summary.Totals.Turns != 1 || len(summary.Days) != 1 || len(summary.Models) != 1 || summary.Models[0].InputTokens != 120 {
		t.Fatalf("summary %d %+v", code, summary)
	}
	if code := e.do("GET", "/api/usage/summary?tz=x", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("bad tz: %d", code)
	}
	var found struct {
		Messages []struct {
			RoomName string `json:"room_name"`
		} `json:"messages"`
	}
	e.do("GET", "/api/search?q=INVOICE", nil, &found)
	if len(found.Messages) != 2 || found.Messages[0].RoomName != "Ops" {
		t.Fatalf("search %+v", found)
	}

	// Rotation: botd saves the new token, then the old one stops working.
	done := make(chan int, 1)
	go func() { done <- e.do("POST", "/api/computers/"+computerID+"/token", nil, nil) }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var tok protocol.Token
	for tok.Token == "" {
		_, data, err := daemon.conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var env protocol.Envelope
		json.Unmarshal(data, &env)
		if env.Type == protocol.TypeToken {
			json.Unmarshal(env.Data, &tok)
		}
	}
	// Until botd confirms, both tokens work.
	if res := e.raw("GET", "/api/daemon/wiki/files", tok.Token, ""); res.StatusCode != 200 {
		t.Fatalf("staged token: %d", res.StatusCode)
	}
	daemon.send(protocol.TypeTokenSaved, protocol.TokenSaved{RequestID: tok.RequestID})
	if code := <-done; code != http.StatusNoContent {
		t.Fatalf("rotate: %d", code)
	}
	if res := e.raw("GET", "/api/daemon/wiki/files", oldToken, ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old token after rotation: %d", res.StatusCode)
	}
	if res := e.raw("GET", "/api/daemon/wiki/files", tok.Token, ""); res.StatusCode != 200 {
		t.Fatalf("new token: %d", res.StatusCode)
	}
}

func TestDirectMessages(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	var agent store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &agent)

	// Opening the DM twice gives the same room, with the agent as its member.
	var dm, again store.Room
	if code := e.do("GET", "/api/agents/"+agent.ID+"/dm", nil, &dm); code != 200 || dm.Kind != "dm" || dm.AgentID != agent.ID || dm.Name != "Ada" || !dm.Memory {
		t.Fatalf("open DM: %d %+v", code, dm)
	}
	e.do("GET", "/api/agents/"+agent.ID+"/dm", nil, &again)
	if again.ID != dm.ID {
		t.Fatalf("second open made another DM: %s vs %s", again.ID, dm.ID)
	}
	if code := e.do("GET", "/api/agents/nope/dm", nil, nil); code != 404 {
		t.Fatalf("DM of a missing agent: %d", code)
	}
	var members []store.Agent
	e.do("GET", "/api/rooms/"+dm.ID+"/agents", nil, &members)
	if len(members) != 1 || members[0].ID != agent.ID {
		t.Fatalf("DM members: %+v", members)
	}

	// Every owner message wakes the agent, no mention needed, with DM wording.
	e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": "hi"}, nil)
	start := daemon.expectStart()
	if start.Agent.ID != agent.ID || !strings.Contains(start.Prompt, "direct message") || strings.Contains(start.Prompt, "chat room") {
		t.Fatalf("DM start: %+v", start)
	}
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Hello!"})
	e.waitMessage(dm.ID, func(m []store.Message) bool { return len(m) == 2 && m[1].Status == "complete" })

	// A DM cannot be renamed, archived or have its members changed.
	for _, body := range []map[string]any{{"name": "x"}, {"archived": true}} {
		if code := e.do("PATCH", "/api/rooms/"+dm.ID, body, nil); code != http.StatusConflict {
			t.Fatalf("PATCH %v: %d", body, code)
		}
	}
	if code := e.do("DELETE", "/api/rooms/"+dm.ID+"/agents/"+agent.ID, nil, nil); code != http.StatusConflict {
		t.Fatalf("remove DM member: %d", code)
	}
	var other store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Bo", "provider": "opencode"}, &other)
	if code := e.do("PUT", "/api/rooms/"+dm.ID+"/agents/"+other.ID, nil, nil); code != http.StatusConflict {
		t.Fatalf("add DM member: %d", code)
	}

	// Renaming the agent renames its DM; search labels it.
	e.do("PATCH", "/api/agents/"+agent.ID, map[string]string{"name": "Ava"}, nil)
	var rooms []store.Room
	e.do("GET", "/api/rooms", nil, &rooms)
	if len(rooms) != 1 || rooms[0].Name != "Ava" {
		t.Fatalf("rooms after rename: %+v", rooms)
	}
	var found struct {
		Messages []struct {
			RoomName string `json:"room_name"`
		} `json:"messages"`
	}
	e.do("GET", "/api/search?q=Hello", nil, &found)
	if len(found.Messages) != 1 || found.Messages[0].RoomName != "DM with Ava" {
		t.Fatalf("search label: %+v", found)
	}

	// Deleting the agent deletes its DM and the DM's folder.
	req, _ := http.NewRequest("PUT", e.srv.URL+"/api/rooms/"+dm.ID+"/files/content?path=note.md", strings.NewReader("x"))
	if res, err := e.client.Do(req); err != nil || res.StatusCode >= 300 {
		t.Fatalf("upload: %v %v", err, res)
	}
	if _, err := os.Stat(filepath.Join(e.filesDir, "rooms", dm.ID)); err != nil {
		t.Fatalf("DM folder missing before delete: %v", err)
	}
	if code := e.do("DELETE", "/api/agents/"+agent.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete agent: %d", code)
	}
	if code := e.do("GET", "/api/rooms/"+dm.ID+"/messages", nil, nil); code != 404 {
		t.Fatalf("DM survived its agent: %d", code)
	}
	if _, err := os.Stat(filepath.Join(e.filesDir, "rooms", dm.ID)); !os.IsNotExist(err) {
		t.Fatalf("DM folder survived: %v", err)
	}
}

func TestContextSettingsRotateSessions(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	var agent store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &agent)
	var dm store.Room
	e.do("GET", "/api/agents/"+agent.ID+"/dm", nil, &dm)

	var got struct {
		Settings dispatch.ContextConfig `json:"settings"`
		Defaults dispatch.ContextConfig `json:"defaults"`
	}
	e.do("GET", "/api/settings/context", nil, &got)
	if got.Settings != dispatch.DefaultContext || got.Defaults != dispatch.DefaultContext {
		t.Fatalf("defaults: %+v", got)
	}
	if code := e.do("PUT", "/api/settings/context", map[string]int{"messages": 0, "token_limit": 0}, nil); code != 400 {
		t.Fatalf("invalid setting: %d", code)
	}
	if code := e.do("PUT", "/api/settings/context", map[string]int{"messages": 2, "token_limit": 20000}, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}

	turn := func(body, session string, input int) protocol.TurnStart {
		e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": body}, nil)
		start := daemon.expectStart()
		usage, _ := json.Marshal(map[string]int{"input_tokens": input})
		daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Session: session, Text: "ok " + body, Usage: usage})
		e.waitMessage(dm.ID, func(m []store.Message) bool { return m[len(m)-1].Body == "ok "+body })
		return start
	}
	turn("one", "s1", 5000)
	if s := turn("two", "", 25000); s.Session != "s1" {
		t.Fatalf("under the limit the session resumes: %q", s.Session)
	}
	// The last reply passed 20000 tokens: the session is compacted into a
	// summary, written in that session and never shown in the conversation.
	compact := daemon.expectStart()
	if compact.Session != "s1" || !strings.Contains(compact.Prompt, "<summary>") {
		t.Fatalf("compaction: %+v", compact)
	}
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: compact.TurnID, Session: "s1", Text: "<summary>Said one and two.</summary>"})
	// Then a new session from the summary and the recent messages.
	s := turn("three", "s2", 5000)
	if s.Session != "" || !strings.Contains(s.Prompt, "Said one and two.") || !strings.Contains(s.Prompt, "ok two") || !strings.Contains(s.Prompt, "three") {
		t.Fatalf("compacted start: session %q prompt %q", s.Session, s.Prompt)
	}
	if s := turn("four", "", 5000); s.Session != "s2" {
		t.Fatalf("the new session resumes: %q", s.Session)
	}

	// The context report, and starting a new session by hand.
	var report struct {
		Agents []dispatch.AgentContext `json:"agents"`
	}
	e.do("GET", "/api/rooms/"+dm.ID+"/context", nil, &report)
	if len(report.Agents) != 1 || !report.Agents[0].Session || report.Agents[0].LastInput != 5000 || report.Agents[0].Unseen != 0 || report.Agents[0].Running {
		t.Fatalf("context: %+v", report)
	}
	if code := e.do("POST", "/api/rooms/"+dm.ID+"/agents/nope/new-session", nil, nil); code != 404 {
		t.Fatalf("new session for a non-member: %d", code)
	}
	if code := e.do("POST", "/api/rooms/"+dm.ID+"/agents/"+agent.ID+"/new-session", nil, nil); code != http.StatusNoContent {
		t.Fatalf("new session: %d", code)
	}
	e.do("GET", "/api/rooms/"+dm.ID+"/context", nil, &report)
	if report.Agents[0].Session {
		t.Fatalf("session kept after reset: %+v", report)
	}
	if s := turn("five", "s3", 5000); s.Session != "" {
		t.Fatalf("after reset the next reply starts fresh: %q", s.Session)
	}
}

func TestRoomMemoryPanel(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	var agent store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Lib", "provider": "opencode", "model": "opencode-go/kimi-k3"}, &agent)
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Notes"}, &room)
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "The shed key is under the pot."}, nil)

	var st struct {
		Memory    bool `json:"memory"`
		Librarian *struct {
			Name    string                    `json:"name"`
			Profile dispatch.LibrarianProfile `json:"profile"`
		} `json:"librarian"`
		LastJob *store.WikiJob `json:"last_job"`
		Pending int            `json:"pending"`
		Running bool           `json:"running"`
	}
	e.do("GET", "/api/rooms/"+room.ID+"/memory", nil, &st)
	if !st.Memory || st.Librarian != nil || st.LastJob != nil || st.Pending != 1 {
		t.Fatalf("before a librarian: %+v", st)
	}
	var fail struct{ Error struct{ Message string } }
	if code := e.do("POST", "/api/rooms/"+room.ID+"/memory/ingest", nil, &fail); code != http.StatusConflict || !strings.Contains(fail.Error.Message, "librarian") {
		t.Fatalf("ingest without librarian: %d %+v", code, fail)
	}
	e.do("PUT", "/api/wiki/librarian", map[string]string{"agent_id": agent.ID}, nil)
	e.do("GET", "/api/rooms/"+room.ID+"/memory", nil, &st)
	if st.Librarian == nil || st.Librarian.Name != "Lib" || st.Librarian.Profile.Model != "opencode-go/kimi-k3" {
		t.Fatalf("librarian: %+v", st.Librarian)
	}

	// Organize now starts a job for this room with the librarian's profile.
	if code := e.do("POST", "/api/rooms/"+room.ID+"/memory/ingest", nil, nil); code != http.StatusAccepted {
		t.Fatalf("ingest: %d", code)
	}
	start := daemon.expectStart()
	if start.Kind != protocol.KindWiki || start.RoomID != room.ID || start.Agent.Model != "opencode-go/kimi-k3" {
		t.Fatalf("job start: %+v", start)
	}
	e.do("GET", "/api/rooms/"+room.ID+"/memory", nil, &st)
	if !st.Running {
		t.Fatalf("running: %+v", st)
	}
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Noted the shed key."})
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.do("GET", "/api/rooms/"+room.ID+"/memory", nil, &st)
		if (st.LastJob != nil && st.LastJob.Status == "complete") || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.LastJob == nil || st.LastJob.Status != "complete" || st.LastJob.FinishedAt == nil || st.Pending != 0 || st.Running {
		t.Fatalf("after the job: %+v", st)
	}
	if code := e.do("POST", "/api/rooms/"+room.ID+"/memory/ingest", nil, &fail); code != http.StatusConflict || !strings.Contains(fail.Error.Message, "Nothing new") {
		t.Fatalf("nothing new: %d %+v", code, fail)
	}
}

// The librarian does system work: it takes no DMs and joins no rooms, and
// an agent already in rooms cannot become the librarian.
func TestLibrarianIsSystemAgent(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, _ := e.pairAndConnect()
	var lib, chat store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Lib", "provider": "opencode"}, &lib)
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &chat)
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "work"}, &room)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+chat.ID, nil, nil)
	var libDM store.Room
	e.do("GET", "/api/agents/"+lib.ID+"/dm", nil, &libDM) // opened while it still chatted

	var fail struct {
		Error struct{ Code string } `json:"error"`
	}
	if code := e.do("PUT", "/api/wiki/librarian", map[string]string{"agent_id": chat.ID}, &fail); code != http.StatusConflict || fail.Error.Code != "AGENT_IN_ROOMS" {
		t.Fatalf("room member as librarian: %d %+v", code, fail)
	}
	if code := e.do("PUT", "/api/wiki/librarian", map[string]string{"agent_id": lib.ID}, nil); code != http.StatusNoContent {
		t.Fatalf("set librarian: %d", code)
	}

	var agents []struct {
		ID            string `json:"id"`
		System        bool   `json:"system"`
		DefaultEffort string `json:"default_effort"`
	}
	e.do("GET", "/api/agents", nil, &agents)
	for _, a := range agents {
		if a.System != (a.ID == lib.ID) {
			t.Fatalf("system flag: %+v", agents)
		}
		if want := dispatch.DefaultEffort(a.ID == lib.ID, false); a.DefaultEffort != want {
			t.Fatalf("default effort: %+v, want %s", a, want)
		}
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/agents/" + lib.ID + "/dm"},
		{"PUT", "/api/rooms/" + room.ID + "/agents/" + lib.ID},
		{"POST", "/api/rooms/" + libDM.ID + "/messages"},
	} {
		fail.Error.Code = ""
		if code := e.do(c.method, c.path, map[string]string{"body": "hi"}, &fail); code != http.StatusConflict || fail.Error.Code != "SYSTEM_AGENT" {
			t.Fatalf("%s %s: %d %+v", c.method, c.path, code, fail)
		}
	}
	// Once it is no longer the librarian, it chats again.
	e.do("PUT", "/api/wiki/librarian", map[string]string{"agent_id": ""}, nil)
	if code := e.do("GET", "/api/agents/"+lib.ID+"/dm", nil, nil); code != 200 {
		t.Fatalf("DM after unsetting librarian: %d", code)
	}
}

func TestAgentEffort(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, _ := e.pairAndConnect()
	var a store.Agent
	if code := e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode", "effort": "High"}, &a); code != 201 || a.Effort != "high" {
		t.Fatalf("create: %d %+v", code, a)
	}
	var fail struct {
		Error struct{ Code string } `json:"error"`
	}
	if code := e.do("PATCH", "/api/agents/"+a.ID, map[string]string{"effort": "huge"}, &fail); code != http.StatusBadRequest || fail.Error.Code != "INVALID_EFFORT" {
		t.Fatalf("bad effort: %d %+v", code, fail)
	}
	if code := e.do("PATCH", "/api/agents/"+a.ID, map[string]string{"effort": ""}, &a); code != 200 || a.Effort != "" {
		t.Fatalf("back to default: %d %+v", code, a)
	}
}

func TestAgentColorAndRoomPreview(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, _ := e.pairAndConnect()

	if code := e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode", "color": "red"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad color: %d", code)
	}
	var agent store.Agent
	if code := e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode", "color": "#6A6BF5"}, &agent); code != 201 || agent.Color != "#6a6bf5" {
		t.Fatalf("create with color: %d %+v", code, agent)
	}
	var updated store.Agent
	if code := e.do("PATCH", "/api/agents/"+agent.ID, map[string]string{"color": ""}, &updated); code != 200 || updated.Color != "" {
		t.Fatalf("clear color: %d %+v", code, updated)
	}

	// The room list carries each room's newest message; empty rooms none.
	var room, empty store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "plans"}, &room)
	e.do("POST", "/api/rooms", map[string]string{"name": "quiet"}, &empty)
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "first"}, nil)
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "second"}, nil)
	var rooms []store.Room
	e.do("GET", "/api/rooms", nil, &rooms)
	for _, r := range rooms {
		switch r.ID {
		case room.ID:
			if r.LastMessage == nil || r.LastMessage.Body != "second" || r.LastMessage.AuthorKind != "owner" {
				t.Fatalf("preview: %+v", r.LastMessage)
			}
		case empty.ID:
			if r.LastMessage != nil {
				t.Fatalf("empty room preview: %+v", r.LastMessage)
			}
		}
	}
}

func TestValidAgentName(t *testing.T) {
	for name, want := range map[string]bool{
		"Ada": true, "bob-2": true, "test opencode": true, "a": true,
		"": false, " ada": false, "ada ": false, "-ada": false, "ada-": false,
		"ada!": false, "123456789012345678901234567890123": false,
	} {
		if got := validAgentName(name); got != want {
			t.Errorf("validAgentName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestDeleteRoom(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	ctx := context.Background()
	computerID, daemon := e.pairAndConnect()
	var agent store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &agent)
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "Doomed"}, &room)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+agent.ID, nil, nil)

	if res := e.raw("PUT", "/api/rooms/"+room.ID+"/files/content?path=a.md", "", "hi"); res.StatusCode != 200 {
		t.Fatalf("upload: %d", res.StatusCode)
	}
	if _, err := e.store.AddNote(ctx, store.Note{RoomID: room.ID, AuthorKind: "owner", AuthorName: "owner", Body: "remember"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.store.SaveWikiPage(ctx, store.WikiRevision{
		Path: "people/ada.md", Body: "# Ada", Author: "librarian",
		Sources: []store.WikiSource{{RoomID: room.ID, FromSeq: 1, ToSeq: 2}},
	}); err != nil {
		t.Fatal(err)
	}

	// A reply is running in the room when it is deleted.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@ada go"}, nil)
	start := daemon.expectStart()

	if code := e.do("DELETE", "/api/rooms/"+room.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}

	// botd is told to stop the turn and to drop its copy of the room.
	var got []string
	for len(got) < 2 {
		rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, data, err := daemon.conn.Read(rctx)
		cancel()
		if err != nil {
			t.Fatalf("frames %v: %v", got, err)
		}
		var env protocol.Envelope
		json.Unmarshal(data, &env)
		switch env.Type {
		case protocol.TypeTurnCancel:
			var m protocol.TurnCancel
			json.Unmarshal(env.Data, &m)
			if m.TurnID != start.TurnID {
				t.Fatalf("cancelled %s, want %s", m.TurnID, start.TurnID)
			}
		case protocol.TypeRoomDeleted:
			var m protocol.RoomDeleted
			json.Unmarshal(env.Data, &m)
			if m.RoomID != room.ID {
				t.Fatalf("room.deleted for %s", m.RoomID)
			}
		}
		got = append(got, env.Type)
	}
	// The turn's late answer is ignored.
	daemon.send(protocol.TypeTurnFailed, protocol.TurnFailed{TurnID: start.TurnID, Code: protocol.CodeCancelled})

	if code := e.do("GET", "/api/rooms/"+room.ID+"/messages", nil, nil); code != http.StatusNotFound {
		t.Fatalf("messages after delete: %d", code)
	}
	if notes, err := e.store.RoomNotes(ctx, room.ID); err != nil || len(notes) != 0 {
		t.Fatalf("notes after delete: %v %v", notes, err)
	}
	if _, err := os.Stat(filepath.Join(e.filesDir, "rooms", room.ID)); !os.IsNotExist(err) {
		t.Fatalf("room folder still there: %v", err)
	}
	if res := e.raw("PUT", "/api/daemon/rooms/"+room.ID+"/files/content?path=late.md", e.lastToken, "late"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("late daemon write: %d", res.StatusCode)
	}
	if rev, err := e.store.WikiPageRevision(ctx, "", "people/ada.md"); err != nil || rev.Body != "# Ada" {
		t.Fatalf("wiki page lost: %+v %v", rev, err)
	}

	// A DM cannot be deleted on its own.
	var dm store.Room
	e.do("GET", "/api/agents/"+agent.ID+"/dm", nil, &dm)
	if code := e.do("DELETE", "/api/rooms/"+dm.ID, nil, nil); code != http.StatusConflict {
		t.Fatalf("delete dm: %d", code)
	}
}

// TestDeleteAgentDropsDM: deleting an agent tells botd to drop its DM's
// local copy, like a deleted room.
func TestDeleteAgentDropsDM(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	var agent store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &agent)
	var dm store.Room
	e.do("GET", "/api/agents/"+agent.ID+"/dm", nil, &dm)
	if code := e.do("DELETE", "/api/agents/"+agent.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete agent: %d", code)
	}
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, data, err := daemon.conn.Read(ctx)
		cancel()
		if err != nil {
			t.Fatalf("no room.deleted: %v", err)
		}
		var env protocol.Envelope
		json.Unmarshal(data, &env)
		if env.Type != protocol.TypeRoomDeleted {
			continue
		}
		var m protocol.RoomDeleted
		json.Unmarshal(env.Data, &m)
		if m.RoomID != dm.ID {
			t.Fatalf("room.deleted for %s, want %s", m.RoomID, dm.ID)
		}
		return
	}
}
