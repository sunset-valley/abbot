package slack

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/files"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

const owner = "UOWNER"

// fakeSlack is the Web API and a Socket Mode endpoint.
type fakeSlack struct {
	t     *testing.T
	srv   *httptest.Server
	mu    sync.Mutex
	calls []call
	ts    int
	envs  chan Envelope
	acks  chan map[string]any
}

type call struct {
	Method string
	Params map[string]string
}

func newFakeSlack(t *testing.T) *fakeSlack {
	f := &fakeSlack{t: t, envs: make(chan Envelope, 16), acks: make(chan map[string]any, 16)}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/api/")
		r.ParseForm()
		params := map[string]string{}
		for k := range r.PostForm {
			params[k] = r.PostForm.Get(k)
		}
		f.mu.Lock()
		f.calls = append(f.calls, call{method, params})
		f.ts++
		ts := f.ts
		f.mu.Unlock()
		out := map[string]any{"ok": true}
		switch method {
		case "apps.connections.open":
			out["url"] = "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/socket"
		case "auth.test":
			out["user_id"] = "UBOT"
		case "chat.postMessage":
			out["ts"] = "100." + string(rune('0'+ts%10))
		case "files.getUploadURLExternal":
			out["upload_url"] = f.srv.URL + "/upload"
			out["file_id"] = "F1"
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) { io.Copy(io.Discard, r.Body) })
	mux.HandleFunc("/download/notes.txt", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer xoxb-test" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte("shopping list"))
	})
	mux.HandleFunc("/socket", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ctx := r.Context()
		c.Write(ctx, websocket.MessageText, []byte(`{"type":"hello"}`))
		go func() {
			for {
				_, data, err := c.Read(ctx)
				if err != nil {
					return
				}
				var ack map[string]any
				json.Unmarshal(data, &ack)
				f.acks <- ack
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case env := <-f.envs:
				data, _ := json.Marshal(env)
				c.Write(ctx, websocket.MessageText, data)
			}
		}
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeSlack) send(typ string, payload any) map[string]any {
	f.t.Helper()
	data, _ := json.Marshal(payload)
	id := "env" + time.Now().Format("150405.000000000")
	f.envs <- Envelope{EnvelopeID: id, Type: typ, Payload: data}
	select {
	case ack := <-f.acks:
		if ack["envelope_id"] != id {
			f.t.Fatalf("ack %v for %s", ack, id)
		}
		return ack
	case <-time.After(5 * time.Second):
		f.t.Fatal("no ack")
		return nil
	}
}

// waitCall waits for a Web API call matching ok.
func (f *fakeSlack) waitCall(method string, ok func(map[string]string) bool) map[string]string {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		for _, c := range f.calls {
			if c.Method == method && ok(c.Params) {
				f.mu.Unlock()
				return c.Params
			}
		}
		f.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
	f.t.Fatalf("no %s call matched", method)
	return nil
}

func (f *fakeSlack) count(method string, ok func(map[string]string) bool) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.Method == method && ok(c.Params) {
			n++
		}
	}
	return n
}

// fakeDaemon records turn starts.
type fakeDaemon struct{ starts chan protocol.TurnStart }

func (d *fakeDaemon) Send(typ string, data any) error {
	if s, ok := data.(protocol.TurnStart); ok {
		d.starts <- s
	}
	return nil
}

func TestBridge(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := hub.New()
	d := dispatch.New(st, h, logger)
	fs := files.New(t.TempDir())

	code, _, _ := st.CreatePairingCode(ctx, time.Minute)
	computer, _, err := st.RedeemPairingCode(ctx, code, "mini")
	if err != nil {
		t.Fatal(err)
	}
	daemon := &fakeDaemon{starts: make(chan protocol.TurnStart, 4)}
	d.Connect(computer.ID, daemon)
	room, _ := st.CreateRoom(ctx, "Kitchen")
	ada, _ := st.CreateAgent(ctx, store.Agent{ComputerID: computer.ID, Name: "Ada", Avatar: "🦊", Provider: "opencode"})
	st.AddRoomAgent(ctx, room.ID, ada.ID)

	slack := newFakeSlack(t)
	b := &Bridge{
		Client: &Client{BaseURL: slack.srv.URL + "/api/", AppToken: "xapp-test", BotToken: "xoxb-test"},
		Store:  st, Hub: h, Dispatcher: d, Files: fs, OwnerID: owner, Logger: logger,
	}
	go b.Run(ctx)

	// Commands: owner only; link by room name.
	reply := func(ack map[string]any) string { return ack["payload"].(map[string]any)["text"].(string) }
	if r := reply(slack.send("slash_commands", map[string]string{"user_id": "UOTHER", "channel_id": "C1", "text": "link kitchen"})); !strings.Contains(r, "Only the owner") {
		t.Fatalf("stranger got %q", r)
	}
	if r := reply(slack.send("slash_commands", map[string]string{"user_id": owner, "channel_id": "C1", "text": "link kitchen"})); !strings.Contains(r, "Linked to *Kitchen*") || !strings.Contains(r, "@Ada") {
		t.Fatalf("link reply %q", r)
	}

	// A stranger's message is ignored; the owner's, with a file, reaches the
	// room and wakes Ada. A redelivery is ignored.
	msg := func(user, ts, text string, withFile bool) map[string]any {
		ev := map[string]any{"type": "message", "channel": "C1", "channel_type": "channel", "user": user, "ts": ts, "text": text}
		if withFile {
			ev["subtype"] = "file_share"
			ev["files"] = []map[string]any{{"name": "notes.txt", "url_private_download": slack.srv.URL + "/download/notes.txt", "size": 13}}
		}
		return map[string]any{"event": ev}
	}
	slack.send("events_api", msg("UOTHER", "1.1", "@ada ignore me", false))
	slack.send("events_api", msg(owner, "1.2", "&lt;hi&gt; @ada read <https://example.com|this>", true))
	slack.send("events_api", msg(owner, "1.2", "&lt;hi&gt; @ada read <https://example.com|this>", true))
	var start protocol.TurnStart
	select {
	case start = <-daemon.starts:
	case <-time.After(5 * time.Second):
		t.Fatal("no turn started")
	}
	msgs, _ := st.ListMessages(ctx, room.ID, 0, 10)
	if len(msgs) != 2 || msgs[0].Source != "slack" || msgs[0].Body != "<hi> @ada read this (https://example.com)" {
		t.Fatalf("room messages %+v", msgs)
	}
	if rc, _, err := fs.Open(room.ID, "slack/notes.txt"); err != nil {
		t.Fatal("file not saved:", err)
	} else {
		rc.Close()
	}

	// Ada's reply is posted as Ada, updated while streaming, finished with
	// the final text, and her file is shared.
	post := slack.waitCall("chat.postMessage", func(p map[string]string) bool { return p["username"] == "🦊 Ada" })
	if post["channel"] != "C1" {
		t.Fatalf("posted to %q", post["channel"])
	}
	d.HandleFrame(computer.ID, envelope(protocol.TypeTurnText, protocol.TurnText{TurnID: start.TurnID, Delta: "Working on **it**"}))
	slack.waitCall("chat.update", func(p map[string]string) bool { return p["text"] == "Working on *it* …" })
	fs.Write(room.ID, "out.md", strings.NewReader("# Out"))
	d.HandleFrame(computer.ID, envelope(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Done, see [out](out.md)", Files: []string{"out.md"}}))
	slack.waitCall("chat.update", func(p map[string]string) bool { return p["text"] == "Done, see out (`out.md`)" })
	slack.waitCall("files.completeUploadExternal", func(p map[string]string) bool { return p["channel_id"] == "C1" })

	// Owner messages from the web are mirrored; ones from Slack are not.
	d.PostOwnerMessage(ctx, room.ID, "from the web")
	slack.waitCall("chat.postMessage", func(p map[string]string) bool { return p["username"] == "owner (web)" && p["text"] == "from the web" })
	if n := slack.count("chat.postMessage", func(p map[string]string) bool { return strings.Contains(p["text"], "@ada read") }); n != 0 {
		t.Fatalf("Slack message echoed back %d times", n)
	}

	// It mentions no one, so Ada may answer; she passes, and the pass never
	// reaches Slack.
	adaPosts := func() int {
		return slack.count("chat.postMessage", func(p map[string]string) bool { return p["username"] == "🦊 Ada" })
	}
	before := adaPosts()
	select {
	case start = <-daemon.starts:
	case <-time.After(5 * time.Second):
		t.Fatal("an unaddressed room message started no turn")
	}
	d.HandleFrame(computer.ID, envelope(protocol.TypeTurnText, protocol.TurnText{TurnID: start.TurnID, Delta: "NO_REP"}))
	d.HandleFrame(computer.ID, envelope(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "NO_REPLY"}))
	time.Sleep(200 * time.Millisecond)
	if n := adaPosts(); n != before {
		t.Fatalf("a pass was posted to Slack: %d -> %d", before, n)
	}
	// One she answers is posted once it is done.
	d.PostOwnerMessage(ctx, room.ID, "lunch anyone?")
	select {
	case start = <-daemon.starts:
	case <-time.After(5 * time.Second):
		t.Fatal("an unaddressed room message started no turn")
	}
	d.HandleFrame(computer.ID, envelope(protocol.TypeTurnText, protocol.TurnText{TurnID: start.TurnID, Delta: "Me!"}))
	d.HandleFrame(computer.ID, envelope(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Me!"}))
	slack.waitCall("chat.postMessage", func(p map[string]string) bool { return p["username"] == "🦊 Ada" && p["text"] == "Me!" })

	// An unlinked DM goes to the default room, and says so once.
	dm := func(ts string) map[string]any {
		return map[string]any{"event": map[string]any{"type": "message", "channel": "D1", "channel_type": "im", "user": owner, "ts": ts, "text": "hello"}}
	}
	slack.send("events_api", dm("2.1"))
	slack.send("events_api", dm("2.2"))
	slack.waitCall("chat.postMessage", func(p map[string]string) bool { return p["channel"] == "D1" })
	time.Sleep(200 * time.Millisecond)
	if n := slack.count("chat.postMessage", func(p map[string]string) bool { return p["channel"] == "D1" }); n != 1 {
		t.Fatalf("DM notice sent %d times", n)
	}
	if room, err := st.SlackRoom(ctx, "D1"); err != nil {
		t.Fatal("DM not linked:", err)
	} else if msgs, _ := st.ListMessages(ctx, room, 0, 10); len(msgs) != 2 {
		t.Fatalf("default room has %d messages", len(msgs))
	}

	// Changing a finished reply later (such as "Forget") does not share its
	// files again.
	uploads := slack.count("files.completeUploadExternal", func(map[string]string) bool { return true })
	agentMsgs, _ := st.ListMessages(ctx, room.ID, 0, 10)
	for _, m := range agentMsgs {
		if m.AuthorKind == "agent" {
			h.Publish(hub.Event{Type: dispatch.EventMessageUpdated, Data: m})
		}
	}
	time.Sleep(200 * time.Millisecond)
	if n := slack.count("files.completeUploadExternal", func(map[string]string) bool { return true }); n != uploads {
		t.Fatalf("files shared again: %d -> %d", uploads, n)
	}
	// A channel linked to Ada's DM wakes her without a mention; /bot rooms
	// lists the DM apart from rooms, and a room name never matches a DM.
	if r := reply(slack.send("slash_commands", map[string]string{"user_id": owner, "channel_id": "C2", "text": "link @ada"})); !strings.Contains(r, "direct messages with *Ada*") {
		t.Fatalf("link DM reply %q", r)
	}
	if r := reply(slack.send("slash_commands", map[string]string{"user_id": owner, "channel_id": "C2", "text": "link @nobody"})); !strings.Contains(r, "No agent named") {
		t.Fatalf("link unknown agent %q", r)
	}
	if r := reply(slack.send("slash_commands", map[string]string{"user_id": owner, "channel_id": "C2", "text": "rooms"})); !strings.Contains(r, "*Direct messages*\n• @Ada (linked here)") || !strings.Contains(r, "• Kitchen") {
		t.Fatalf("rooms reply %q", r)
	}
	if r := reply(slack.send("slash_commands", map[string]string{"user_id": owner, "channel_id": "C3", "text": "link ada"})); !strings.Contains(r, "No room named") {
		t.Fatalf("room name matched a DM: %q", r)
	}
	slack.send("events_api", map[string]any{"event": map[string]any{"type": "message", "channel": "C2", "channel_type": "channel", "user": owner, "ts": "3.1", "text": "no mention here"}})
	select {
	case start = <-daemon.starts:
	case <-time.After(5 * time.Second):
		t.Fatal("DM message started no turn")
	}
	if dmRoom, _ := st.FindDM(ctx, ada.ID); start.RoomID != dmRoom.ID {
		t.Fatalf("turn in %s, want the DM %s", start.RoomID, dmRoom.ID)
	}

	// A quiet routine run never reaches Slack; a report does, after it is
	// done, under the routine's name. The commands list and pause routines.
	rt, err := d.CreateRoutine(ctx, room.ID, ada.ID, "owner", dispatch.RoutineInput{
		Name: ptr("Brief"), Prompt: ptr("Check."), Cron: ptr("0 8 * * *"), TZ: ptr("UTC"),
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	runRoutine := func(text string) {
		t.Helper()
		var err error
		for i := 0; i < 100; i++ { // the last turn may still hold Ada's slot
			if err = d.RunRoutineNow(ctx, rt.ID); !errors.Is(err, dispatch.ErrAgentBusy) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(err)
		}
		start := <-daemon.starts
		d.HandleFrame(computer.ID, envelope(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: text}))
	}
	runRoutine("NOTHING_NEW")
	runRoutine("Found a change")
	slack.waitCall("chat.postMessage", func(p map[string]string) bool {
		return p["channel"] == "C1" && strings.Contains(p["text"], "⏰ _Brief_") && strings.Contains(p["text"], "Found a change")
	})
	slack.waitCall("chat.update", func(p map[string]string) bool {
		return strings.HasPrefix(p["text"], "⏰ _Brief_") && strings.Contains(p["text"], "Found a change")
	})
	if n := slack.count("chat.update", func(p map[string]string) bool { return p["text"] == "Found a change" }); n != 0 {
		t.Fatalf("final update lost the routine header %d times", n)
	}
	if n := slack.count("chat.postMessage", func(p map[string]string) bool {
		return strings.Contains(p["text"], "NOTHING_NEW") || p["text"] == "Check."
	}); n != 0 {
		t.Fatalf("quiet run or trigger posted %d times", n)
	}
	if r := reply(slack.send("slash_commands", map[string]string{"user_id": owner, "channel_id": "C1", "text": "routines"})); !strings.Contains(r, "*Brief*") || !strings.Contains(r, "(on, next") {
		t.Fatalf("routines reply %q", r)
	}
	if r := reply(slack.send("slash_commands", map[string]string{"user_id": owner, "channel_id": "C1", "text": "routine pause brief"})); r != "Paused *Brief*." {
		t.Fatalf("pause reply %q", r)
	}
	if got, _ := st.GetRoutine(ctx, rt.ID); got.Enabled {
		t.Fatal("routine still on")
	}

	if !b.Connected() {
		t.Fatal("bridge should report connected")
	}
}

func ptr[T any](v T) *T { return &v }

func envelope(typ string, data any) protocol.Envelope {
	raw, _ := json.Marshal(data)
	return protocol.Envelope{Type: typ, Data: raw}
}

func TestText(t *testing.T) {
	if got := FromSlack("<@U1> see <#C1|general> &amp; <https://a.b/c>"); got != "see general & https://a.b/c" {
		t.Fatalf("FromSlack %q", got)
	}
	if got := ToSlack("## Plan\n**bold** [site](https://x.y) [file](notes/a.md) a<b ~~old~~"); got != "*Plan*\n*bold* <https://x.y|site> file (`notes/a.md`) a&lt;b ~old~" {
		t.Fatalf("ToSlack %q", got)
	}
	if got := Render(store.Message{Status: store.StatusFailed, Error: "boom"}); got != "_Failed: boom_" {
		t.Fatalf("Render %q", got)
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("记忆库", 4); got != "记" {
		t.Fatalf("Truncate split a character: %q", got)
	}
}
