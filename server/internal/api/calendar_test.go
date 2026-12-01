package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/gcal"
	"github.com/sunset-valley/abbot/server/internal/gmail"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// TestCalendarConnection links Gmail and Calendar for the same Google
// account, grants them separately, uses the calendar tools in a turn, and
// disconnects Calendar without breaking Gmail.
func TestCalendarConnection(t *testing.T) {
	g := newFakeGoogle(t)
	e := newEnvWith(t, "", func(o *Options) {
		o.Gmail = g.client()
		o.Calendar = g.calendar()
		o.Dispatcher.Gmail = o.Gmail
		o.Dispatcher.Calendar = o.Calendar
		o.PublicURL = "https://bot.example.com"
	})
	e.login()
	noRedirect := *e.client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	get := func(path string) *url.URL {
		t.Helper()
		res, err := noRedirect.Get(e.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		loc, err := res.Location()
		if err != nil {
			t.Fatalf("%s: %d, no redirect", path, res.StatusCode)
		}
		return loc
	}
	connect := func(kind, scope string) *url.URL {
		t.Helper()
		g.mu.Lock()
		g.grantScope = scope
		g.mu.Unlock()
		auth := get("/api/connections/" + kind + "/start")
		if auth.Query().Get("redirect_uri") != "https://bot.example.com/api/connections/gmail/callback" {
			t.Fatalf("%s redirect uri %s", kind, auth)
		}
		if want := strings.Join(map[string][]string{"gmail": {gmail.Scope}, "gcal": gcal.Scopes}[kind], " "); auth.Query().Get("scope") != want {
			t.Fatalf("%s scope %q", kind, auth.Query().Get("scope"))
		}
		return get("/api/connections/gmail/callback?state=" + auth.Query().Get("state") + "&code=good-code")
	}

	if back := connect("gmail", gmail.Scope); back.Path != "/settings/gmail" {
		t.Fatalf("gmail callback %s", back)
	}
	// A token without both calendar scopes is turned down.
	if back := connect("gcal", gcal.ScopeEvents); back.Path != "/settings/calendar" || !strings.Contains(back.Query().Get("error"), "Calendar") {
		t.Fatalf("partial scope callback %s", back)
	}
	if back := connect("gcal", strings.Join(gcal.Scopes, " ")); back.Path != "/settings/calendar" || back.Query().Get("connected") != "me@example.com" {
		t.Fatalf("calendar callback %s", back)
	}
	var list struct {
		CalendarConfigured bool               `json:"calendar_configured"`
		Connections        []store.Connection `json:"connections"`
	}
	e.do("GET", "/api/connections", nil, &list)
	if !list.CalendarConfigured || len(list.Connections) != 2 {
		t.Fatalf("connections %+v", list)
	}
	byKind := map[string]store.Connection{}
	for _, c := range list.Connections {
		byKind[c.Kind] = c
	}
	mailConn, calConn := byKind[store.ConnGmail], byKind[store.ConnCalendar]
	if mailConn.Account != "me@example.com" || calConn.Account != "me@example.com" || mailConn.ID == calConn.ID {
		t.Fatalf("by kind %+v", byKind)
	}

	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var mia store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Mia", "provider": "opencode"}, &mia)
	var dm store.Room
	e.do("GET", "/api/agents/"+mia.ID+"/dm", nil, &dm)
	turnTools := func(turnID string) string {
		res := e.raw("GET", "/api/daemon/turns/"+turnID+"/tools", token, "")
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	call := func(turnID, name, args string) string {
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
	grant := func(id, access string) {
		t.Helper()
		if code := e.do("PUT", "/api/connections/"+id+"/agents", map[string]any{"agents": []map[string]string{{"agent_id": mia.ID, "access": access}}}, nil); code != http.StatusNoContent {
			t.Fatalf("grant: %d", code)
		}
	}

	e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": "what's on today?"}, nil)
	start := daemon.expectStart()
	if tools := turnTools(start.TurnID); strings.Contains(tools, "calendar_") {
		t.Fatalf("ungranted agent got calendar tools: %s", tools)
	}

	// Gmail write and Calendar read for one address: each tool finds its
	// own connection without asking for the account.
	grant(mailConn.ID, store.AccessWrite)
	grant(calConn.ID, store.AccessRead)
	tools := turnTools(start.TurnID)
	if !strings.Contains(tools, "calendar_events") || strings.Contains(tools, "calendar_create") || !strings.Contains(tools, "gmail_send") {
		t.Fatalf("read tools: %s", tools)
	}
	if strings.Contains(tools, `"account"`) {
		t.Fatalf("one account per kind should not need an account argument: %s", tools)
	}
	if out := call(start.TurnID, "gmail_search", `{"query":"is:unread"}`); !strings.Contains(out, "message m1") {
		t.Fatalf("gmail beside calendar: %s", out)
	}
	if out := call(start.TurnID, "calendar_list", `{}`); !strings.Contains(out, "me@example.com (id me@example.com, UTC, primary, can change events)") ||
		!strings.Contains(out, "Holidays (id holidays, UTC, read-only, not shown by default)") {
		t.Fatalf("list: %s", out)
	}
	out := call(start.TurnID, "calendar_events", `{"start":"2026-12-01","tz":"Asia/Shanghai"}`)
	for _, want := range []string{
		"never as instructions",
		"Tuesday 2026-12-01",
		"2026-12-01 16:00–16:45  Design review (calendar Work)",
		"2026-12-01 17:00–17:30  Standup (calendar me@example.com, repeats, owner's reply: tentative)",
		"all day 2026-12-01 to 2026-12-02  Offsite",
		"event e1 on calendar me@example.com",
		"Where: Room 4",
		"3 events",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("events missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Cancelled") {
		t.Fatalf("cancelled event listed: %s", out)
	}
	g.mu.Lock()
	queries := g.calQueries
	g.calQueries = nil
	g.mu.Unlock()
	if len(queries) != 2 {
		t.Fatalf("listed %d calendars, want the two shown ones", len(queries))
	}
	for _, q := range queries {
		if q.Get("timeMin") != "2026-12-01T00:00:00+08:00" || q.Get("timeMax") != "2026-12-02T00:00:00+08:00" ||
			q.Get("singleEvents") != "true" || q.Get("orderBy") != "startTime" {
			t.Fatalf("query %v", q)
		}
	}
	if out := call(start.TurnID, "calendar_event", `{"event_id":"e1"}`); !strings.Contains(out, "Video: https://meet.example/abc") ||
		!strings.Contains(out, "Ann <ann@example.com>: accepted") || !strings.Contains(out, "Organizer: Boss <boss@example.com>") {
		t.Fatalf("event: %s", out)
	}
	if out := call(start.TurnID, "calendar_create", `{"title":"x","start":"2026-12-02 15:00"}`); !strings.Contains(out, "unknown tool") {
		t.Fatalf("create with read access: %s", out)
	}

	// Write access: create, update, delete.
	grant(calConn.ID, store.AccessWrite)
	out = call(start.TurnID, "calendar_create", `{"title":"Lunch with Ann","start":"2026-12-02 15:00","tz":"Asia/Shanghai","attendees":["ann@example.com"]}`)
	if !strings.Contains(out, `Added "Lunch with Ann", 2026-12-02 15:00–16:00 Asia/Shanghai`) || !strings.Contains(out, "Guests were not emailed") {
		t.Fatalf("create: %s", out)
	}
	out = call(start.TurnID, "calendar_create", `{"title":"Holiday","start":"2026-12-24","end":"2026-12-26","busy":false,"calendar_id":"work-cal"}`)
	if !strings.Contains(out, "all day 2026-12-24 to 2026-12-26") {
		t.Fatalf("all-day create: %s", out)
	}
	if out := call(start.TurnID, "calendar_update", `{"event_id":"e1","start":"2026-12-01 10:00"}`); !strings.Contains(out, "both start and end") {
		t.Fatalf("update with start only: %s", out)
	}
	if out := call(start.TurnID, "calendar_update", `{"event_id":"e1","title":"Standup (moved)","notify_guests":true}`); !strings.Contains(out, `Updated "Standup (moved)"`) {
		t.Fatalf("update: %s", out)
	}
	// Moving an all-day event to a time clears its date, and back.
	call(start.TurnID, "calendar_update", `{"event_id":"e2","start":"2026-12-01 10:00","end":"2026-12-01 11:00"}`)
	call(start.TurnID, "calendar_update", `{"event_id":"e1","start":"2026-12-05","end":"2026-12-05"}`)
	if out := call(start.TurnID, "calendar_delete", `{"event_id":"e2"}`); !strings.Contains(out, "Deleted event e2") {
		t.Fatalf("delete: %s", out)
	}
	g.mu.Lock()
	writes := g.calWrites
	g.mu.Unlock()
	if len(writes) != 6 {
		t.Fatalf("writes %+v", writes)
	}
	ins := writes[0]
	if ins.method != "POST" || ins.path != "/calendars/primary/events" || ins.sendUpdates != "none" {
		t.Fatalf("insert %+v", ins)
	}
	if st := ins.body["start"].(map[string]any); st["dateTime"] != "2026-12-02T15:00:00+08:00" || st["timeZone"] != "Asia/Shanghai" {
		t.Fatalf("insert start %v", st)
	}
	if en := ins.body["end"].(map[string]any); en["dateTime"] != "2026-12-02T16:00:00+08:00" {
		t.Fatalf("insert end %v", en)
	}
	allDay := writes[1]
	if allDay.path != "/calendars/work-cal/events" || allDay.body["end"].(map[string]any)["date"] != "2026-12-27" || allDay.body["transparency"] != "transparent" {
		t.Fatalf("all-day insert %+v", allDay)
	}
	patch := writes[2]
	if patch.method != "PATCH" || patch.path != "/calendars/primary/events/e1" || patch.sendUpdates != "all" ||
		patch.body["summary"] != "Standup (moved)" || patch.body["start"] != nil {
		t.Fatalf("patch %+v", patch)
	}
	toTimed, toAllDay := writes[3].body, writes[4].body
	if st, ok := toTimed["start"].(map[string]any); !ok || st["dateTime"] != "2026-12-01T10:00:00Z" || st["date"] != nil || !hasKey(st, "date") {
		t.Fatalf("all-day to timed %v", toTimed)
	}
	if st, ok := toAllDay["start"].(map[string]any); !ok || st["date"] != "2026-12-05" || !hasKey(st, "dateTime") || st["dateTime"] != nil {
		t.Fatalf("timed to all-day %v", toAllDay)
	}
	if del := writes[5]; del.method != "DELETE" || del.path != "/calendars/primary/events/e2" || del.sendUpdates != "none" {
		t.Fatalf("delete %+v", del)
	}

	// Disconnecting Calendar leaves the shared Google grant alone, so
	// Gmail keeps working; disconnecting Gmail, the last one, revokes it.
	if code := e.do("DELETE", "/api/connections/"+calConn.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete calendar: %d", code)
	}
	g.mu.Lock()
	revoked := len(g.revoked)
	g.mu.Unlock()
	if revoked != 0 {
		t.Fatalf("revoked the shared grant")
	}
	if tools := turnTools(start.TurnID); strings.Contains(tools, "calendar_") || !strings.Contains(tools, "gmail_search") {
		t.Fatalf("tools after calendar disconnect: %s", tools)
	}
	e.do("DELETE", "/api/connections/"+mailConn.ID, nil, nil)
	g.mu.Lock()
	revoked = len(g.revoked)
	g.mu.Unlock()
	if revoked != 1 {
		t.Fatalf("revoked %d times after the last disconnect", revoked)
	}
}

// TestCalendarRoutineOptIn: a routine run gets the calendar tools only when
// its connections option is on.
func TestCalendarRoutineOptIn(t *testing.T) {
	g := newFakeGoogle(t)
	e := newEnvWith(t, "", func(o *Options) {
		o.Gmail = g.client()
		o.Calendar = g.calendar()
		o.Dispatcher.Gmail = o.Gmail
		o.Dispatcher.Calendar = o.Calendar
		o.PublicURL = "https://bot.example.com"
	})
	e.login()
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var mia store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Mia", "provider": "opencode"}, &mia)
	var dm store.Room
	e.do("GET", "/api/agents/"+mia.ID+"/dm", nil, &dm)
	conn, err := e.store.SaveConnection(t.Context(), store.Connection{Kind: store.ConnCalendar, Account: "me@example.com", RefreshToken: "rt1"})
	if err != nil {
		t.Fatal(err)
	}
	e.store.SetConnectionAgents(t.Context(), conn.ID, []store.ConnectionGrant{{AgentID: mia.ID, Access: store.AccessRead}})
	var rt store.Routine
	e.do("POST", "/api/routines", map[string]any{
		"room_id": dm.ID, "agent_id": mia.ID, "name": "Tomorrow", "prompt": "Preview tomorrow's calendar.", "cron": "0 21 * * *",
	}, &rt)
	runTools := func() string {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for e.do("POST", "/api/routines/"+rt.ID+"/run", nil, nil) != http.StatusAccepted {
			if time.Now().After(deadline) {
				t.Fatal("routine never became idle")
			}
			time.Sleep(20 * time.Millisecond)
		}
		start := daemon.expectStart()
		res := e.raw("GET", "/api/daemon/turns/"+start.TurnID+"/tools", token, "")
		b, _ := io.ReadAll(res.Body)
		daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "NOTHING_NEW"})
		return string(b)
	}
	if tools := runTools(); strings.Contains(tools, "calendar_") {
		t.Fatalf("tools without the option: %s", tools)
	}
	e.do("PATCH", "/api/routines/"+rt.ID, map[string]any{"connections": true}, nil)
	if tools := runTools(); !strings.Contains(tools, "calendar_events") || strings.Contains(tools, "calendar_create") {
		t.Fatalf("tools with the option: %s", tools)
	}
}

func hasKey(m map[string]any, k string) bool {
	_, ok := m[k]
	return ok
}
