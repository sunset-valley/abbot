package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

type routineList struct {
	Routines []struct {
		store.Routine
		NextRuns []time.Time `json:"next_runs"`
	} `json:"routines"`
	Today int64 `json:"today"`
}

func (te *taskEnv) routines() routineList {
	var l routineList
	te.do("GET", "/api/routines?room_id="+te.room.ID, nil, &l)
	return l
}

func (te *taskEnv) runs(id string) []store.RoutineRun {
	var runs []store.RoutineRun
	te.do("GET", "/api/routines/"+id+"/runs", nil, &runs)
	return runs
}

// waitRun waits for the routine to have a run with that status.
func (te *taskEnv) waitRun(id, status string) store.RoutineRun {
	te.t.Helper()
	return te.waitRuns(id, status, 1)
}

// waitRuns waits for the routine to have n runs with that status.
func (te *taskEnv) waitRuns(id, status string, n int) store.RoutineRun {
	te.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var found []store.RoutineRun
		for _, r := range te.runs(id) {
			if r.Status == status {
				found = append(found, r)
			}
		}
		if len(found) >= n {
			return found[0]
		}
		if time.Now().After(deadline) {
			te.t.Fatalf("routine %s never had %d %s runs: %+v", id, n, status, te.runs(id))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// runNow presses "Run now", waiting out the moment a finished turn still
// holds the agent's slot.
func (te *taskEnv) runNow(id string) int {
	te.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		code := te.do("POST", "/api/routines/"+id+"/run", nil, nil)
		if code != http.StatusConflict || time.Now().After(deadline) {
			return code
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRoutineRuns(t *testing.T) {
	te := newTaskEnv(t, "Scout")
	scout := te.agents["Scout"]
	var rt store.Routine
	if code := te.do("POST", "/api/routines", map[string]any{
		"room_id": te.room.ID, "agent_id": scout.ID, "name": "Morning brief", "prompt": "Check the site.",
		"cron": "0 8 * * 1-5", "tz": "Asia/Shanghai",
	}, &rt); code != http.StatusCreated || rt.NextRunAt == nil || !rt.Enabled {
		t.Fatalf("create: %d %+v", code, rt)
	}
	for _, bad := range []map[string]any{
		{"room_id": te.room.ID, "agent_id": scout.ID, "name": "x", "prompt": "y", "cron": "0 0 31 2 *"},
		{"room_id": te.room.ID, "agent_id": scout.ID, "name": "x", "prompt": "y"},
		{"room_id": te.room.ID, "agent_id": scout.ID, "name": "x", "prompt": "y", "cron": "* * * * *", "tz": "Mars/Base"},
		{"room_id": te.room.ID, "agent_id": scout.ID, "name": "x", "prompt": "y", "at": "2001-01-01 09:00"},
	} {
		if code := te.do("POST", "/api/routines", bad, nil); code != http.StatusBadRequest {
			t.Fatalf("%v: %d", bad, code)
		}
	}
	if l := te.routines(); len(l.Routines) != 1 || len(l.Routines[0].NextRuns) != 3 {
		t.Fatalf("list %+v", l)
	}

	// A run is a fresh, lean session that sees only the job and its state.
	if code := te.do("POST", "/api/routines/"+rt.ID+"/run", nil, nil); code != http.StatusAccepted {
		t.Fatalf("run now: %d", code)
	}
	start := te.daemon.expectStart()
	if start.Routine == nil || start.Routine.ID != rt.ID || start.Routine.Browser || start.Session != "" || !start.Tools {
		t.Fatalf("routine start %+v", start)
	}
	if !strings.Contains(start.Prompt, "Check the site.") || !strings.Contains(start.Prompt, "no state yet") || strings.Contains(start.Prompt, "Recent messages") {
		t.Fatalf("routine prompt:\n%s", start.Prompt)
	}
	if code := te.do("POST", "/api/routines/"+rt.ID+"/run", nil, nil); code != http.StatusConflict {
		t.Fatalf("run while running: %d", code)
	}
	if out := te.tool(start.TurnID, "routine_create", `{"name":"x","prompt":"y","cron":"* * * * *"}`); !strings.Contains(out, "unknown tool") {
		t.Fatalf("a run may only update its routine: %s", out)
	}
	if out := te.tool(start.TurnID, "routine_update", `{"state":"`+strings.Repeat("x", 2001)+`"}`); !strings.Contains(out, "2000") {
		t.Fatalf("long state: %s", out)
	}
	if out := te.tool(start.TurnID, "routine_update", `{"state":"seen A"}`); !strings.Contains(out, "Saved the state") {
		t.Fatalf("state: %s", out)
	}
	te.done(start.TurnID, "NOTHING_NEW")
	te.waitRun(rt.ID, store.RunQuiet)
	ms := te.waitMessage(te.room.ID, func(ms []store.Message) bool {
		return len(ms) >= 2 && ms[len(ms)-1].Status == store.StatusComplete
	})
	for _, m := range ms[len(ms)-2:] {
		if !m.Quiet || m.RoutineID != rt.ID || m.Memory {
			t.Fatalf("quiet run message %+v", m)
		}
	}

	// The next run gets the state; a report is not quiet.
	te.runNow(rt.ID)
	start = te.daemon.expectStart()
	if !strings.Contains(start.Prompt, "seen A") {
		t.Fatalf("state missing:\n%s", start.Prompt)
	}
	te.done(start.TurnID, "B changed. @Scout look")
	te.waitRun(rt.ID, store.RunOK)

	// The conversation's next turn sees the report but not the quiet run,
	// and a routine reply's @mention woke nobody.
	te.do("POST", "/api/rooms/"+te.room.ID+"/messages", map[string]string{"body": "@Scout thanks"}, nil)
	start = te.daemon.expectStart()
	if start.Routine != nil || !strings.Contains(start.Prompt, "B changed") || strings.Contains(start.Prompt, "NOTHING_NEW") {
		t.Fatalf("conversation prompt:\n%s", start.Prompt)
	}
	te.done(start.TurnID, "ok")
	te.waitBody("ok")

	// Three failed runs in a row pause the routine.
	for i := 0; i < 3; i++ {
		te.runNow(rt.ID)
		start = te.daemon.expectStart()
		te.daemon.send(protocol.TypeTurnFailed, protocol.TurnFailed{TurnID: start.TurnID, Code: protocol.CodeProviderError, Message: "boom"})
		te.waitRuns(rt.ID, store.RunFailed, i+1)
	}
	te.waitBody("after 3 failed runs")
	if l := te.routines(); l.Routines[0].Enabled || l.Routines[0].NextRunAt != nil {
		t.Fatalf("not paused: %+v", l.Routines[0])
	}
	var resumed store.Routine
	if code := te.do("PATCH", "/api/routines/"+rt.ID, map[string]any{"enabled": true}, &resumed); code != http.StatusOK || !resumed.Enabled || resumed.Failures != 0 || resumed.NextRunAt == nil {
		t.Fatalf("resume: %d %+v", code, resumed)
	}
	te.daemon.expectNothing()
}

func TestRoutineSchedule(t *testing.T) {
	te := newTaskEnv(t, "Scout")
	scout := te.agents["Scout"]
	var rt store.Routine
	te.do("POST", "/api/routines", map[string]any{
		"room_id": te.room.ID, "agent_id": scout.ID, "name": "Tick", "prompt": "Count.", "cron": "*/5 * * * *", "tz": "UTC",
	}, &rt)
	ctx := context.Background()
	due := *rt.NextRunAt

	te.dispatch.RoutineTick(ctx, due.Add(-time.Second))
	te.dispatch.RoutineTick(ctx, due.Add(30*time.Second))
	start := te.daemon.expectStart()
	if start.Routine == nil {
		t.Fatalf("scheduled start %+v", start)
	}
	// Still running at the next run time: that run is skipped.
	next := due.Add(5 * time.Minute)
	te.dispatch.RoutineTick(ctx, next.Add(time.Second))
	te.waitRun(rt.ID, store.RunSkipped)
	te.done(start.TurnID, "NOTHING_NEW")
	te.waitRun(rt.ID, store.RunQuiet)

	// The server was down: a run long past its time is missed (skip policy).
	later := next.Add(5 * time.Minute)
	te.dispatch.RoutineTick(ctx, later.Add(time.Hour))
	te.waitRun(rt.ID, store.RunMissed)

	// The daily budget caps runs, with one notice.
	te.do("PUT", "/api/settings/routines", map[string]any{"timezone": "UTC", "budget": 1}, nil)
	te.runNow(rt.ID)
	start = te.daemon.expectStart()
	te.daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "report", Usage: []byte(`{"input_tokens":5,"output_tokens":2}`)})
	te.waitRun(rt.ID, store.RunOK)
	if code := te.runNow(rt.ID); code != http.StatusConflict {
		t.Fatalf("run over budget: %d, want 409", code)
	}
	te.waitRun(rt.ID, store.RunCapped)
	te.waitBody("today's token budget")

	// Removing the agent from the room pauses its routines there.
	te.do("DELETE", "/api/rooms/"+te.room.ID+"/agents/"+scout.ID, nil, nil)
	if l := te.routines(); l.Routines[0].Enabled {
		t.Fatal("routine still on after the agent left")
	}
	te.daemon.expectNothing()
}

// An offline computer holds a "once" routine's run, and the notice says it
// will still run.
func TestRoutineOfflineOnce(t *testing.T) {
	te := newTaskEnv(t, "Scout")
	var rt store.Routine
	te.do("POST", "/api/routines", map[string]any{
		"room_id": te.room.ID, "agent_id": te.agents["Scout"].ID, "name": "Tick", "prompt": "Count.",
		"cron": "*/5 * * * *", "tz": "UTC", "missed": "once",
	}, &rt)
	te.daemon.conn.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(5 * time.Second)
	for {
		var computers []struct{ Online bool }
		te.do("GET", "/api/computers", nil, &computers)
		if !computers[0].Online || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	te.dispatch.RoutineTick(context.Background(), rt.NextRunAt.Add(time.Second))
	te.waitRun(rt.ID, store.RunMissed)
	te.waitBody("runs once when the computer is back")
}

func TestAgentCreatesRoutine(t *testing.T) {
	te := newTaskEnv(t, "Scout", "Ada")
	te.do("POST", "/api/rooms/"+te.room.ID+"/messages", map[string]string{"body": "@Scout every weekday at 8 check the site"}, nil)
	start := te.daemon.expectStart()
	out := te.tool(start.TurnID, "routine_create", `{"name":"Site check","prompt":"Check the site.","cron":"0 8 * * 1-5","tz":"Asia/Shanghai","browser":true}`)
	if !strings.Contains(out, "Next runs") || strings.Count(out, "Asia/Shanghai") != 1 {
		t.Fatalf("create: %s", out)
	}
	te.waitBody("@Scout created the routine Site check")
	var made store.Message
	for _, m := range te.waitMessage(te.room.ID, func([]store.Message) bool { return true }) {
		if strings.Contains(m.Body, "created the routine Site check") {
			made = m
		}
	}
	if len(made.Cards) != 1 || made.Cards[0].Kind != store.CardRoutine || made.Cards[0].Title != "Site check" ||
		made.Cards[0].Cron != "0 8 * * 1-5" || made.Cards[0].AgentID != te.agents["Scout"].ID || made.Cards[0].RoutineID == "" {
		t.Fatalf("routine card %+v", made.Cards)
	}
	if text := made.CardsText(); text != "" {
		t.Fatalf("routine card text %q", text)
	}
	if out := te.tool(start.TurnID, "routine_list", `{}`); !strings.Contains(out, "Site check") || !strings.Contains(out, "browser on") {
		t.Fatalf("list: %s", out)
	}
	l := te.routines()
	if len(l.Routines) != 1 || l.Routines[0].CreatedBy != te.agents["Scout"].ID || !l.Routines[0].Enabled {
		t.Fatalf("routines %+v", l)
	}
	if out := te.tool(start.TurnID, "routine_delete", `{"routine":"nope"}`); !strings.Contains(out, "no routine") {
		t.Fatalf("delete unknown: %s", out)
	}
	te.done(start.TurnID, "Done, first run Monday 08:00.")
	te.waitBody("first run Monday")
	// Run now on an agent-created routine with the browser on.
	te.runNow(l.Routines[0].ID)
	start = te.daemon.expectStart()
	if start.Routine == nil || !start.Routine.Browser {
		t.Fatalf("browser routine start %+v", start)
	}
	// A run's reply wakes nobody, even with a mention.
	te.done(start.TurnID, "report for @Ada")
	te.waitRun(l.Routines[0].ID, store.RunOK)
	te.daemon.expectNothing()
}

// The M13 path: the owner asks an agent in its DM, the agent creates the
// routine there, and runs come back to the DM.
func TestDMRoutine(t *testing.T) {
	te := newTaskEnv(t)
	var scout store.Agent
	computers := []store.Computer{}
	te.do("GET", "/api/computers", nil, &computers)
	te.do("POST", "/api/agents", map[string]string{"computer_id": computers[0].ID, "name": "Scout", "provider": "opencode"}, &scout)
	var dm store.Room
	te.do("GET", "/api/agents/"+scout.ID+"/dm", nil, &dm)
	te.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": "every weekday at 8, check the site and tell me what changed"}, nil)
	start := te.daemon.expectStart()
	if !start.DM || !start.Tools {
		t.Fatalf("DM start %+v", start)
	}
	out := te.tool(start.TurnID, "routine_create", `{"name":"Site check","prompt":"Check the site.","cron":"0 8 * * 1-5","browser":true}`)
	if !strings.Contains(out, "Next runs") || strings.Count(out, ";") != 2 {
		t.Fatalf("create in a DM: %s", out)
	}
	te.done(start.TurnID, "Set up.")
	var l routineList
	te.do("GET", "/api/routines?room_id="+dm.ID, nil, &l)
	if len(l.Routines) != 1 || !l.Routines[0].Enabled {
		t.Fatalf("DM routines %+v", l)
	}
	te.runNow(l.Routines[0].ID)
	start = te.daemon.expectStart()
	if !start.DM || start.Routine == nil || start.RoomID != dm.ID || !strings.Contains(start.Prompt, "direct conversation") {
		t.Fatalf("DM routine start %+v", start)
	}
	te.done(start.TurnID, "NOTHING_NEW")
	te.waitRun(l.Routines[0].ID, store.RunQuiet)
	te.daemon.expectNothing()
}

func TestRoutineTimeZoneFollowsBrowser(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	type settings struct {
		TimeZone      string `json:"timezone"`
		FollowBrowser bool   `json:"follow_browser"`
	}
	get := func() settings {
		var s settings
		e.do("GET", "/api/settings/routines", nil, &s)
		return s
	}

	// By default the zone follows the browser, UTC until one reports in.
	if s := get(); s.TimeZone != "UTC" || !s.FollowBrowser {
		t.Fatalf("default: %+v", s)
	}
	if code := e.do("PUT", "/api/settings/browser-timezone", map[string]string{"timezone": "Nowhere/City"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad zone: %d", code)
	}
	e.do("PUT", "/api/settings/browser-timezone", map[string]string{"timezone": "Asia/Shanghai"}, nil)
	if s := get(); s.TimeZone != "Asia/Shanghai" || !s.FollowBrowser {
		t.Fatalf("after report: %+v", s)
	}

	// A fixed zone wins over what the browser reports.
	e.do("PUT", "/api/settings/routines", map[string]any{"timezone": "Europe/Paris", "budget": 0}, nil)
	e.do("PUT", "/api/settings/browser-timezone", map[string]string{"timezone": "America/New_York"}, nil)
	if s := get(); s.TimeZone != "Europe/Paris" || s.FollowBrowser {
		t.Fatalf("fixed: %+v", s)
	}

	// Following the browser again takes the zone it sends.
	e.do("PUT", "/api/settings/routines", map[string]any{"timezone": "Asia/Tokyo", "follow_browser": true, "budget": 0}, nil)
	if s := get(); s.TimeZone != "Asia/Tokyo" || !s.FollowBrowser {
		t.Fatalf("follow again: %+v", s)
	}
}
