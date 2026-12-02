package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// taskEnv is a room with agents on one fake computer.
type taskEnv struct {
	*env
	daemon   *fakeDaemon
	computer string
	token    string
	room     store.Room
	agents   map[string]store.Agent
}

func newTaskEnv(t *testing.T, names ...string) *taskEnv {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	te := &taskEnv{env: e, daemon: daemon, computer: computerID, token: e.lastToken, agents: map[string]store.Agent{}}
	e.do("POST", "/api/rooms", map[string]string{"name": "Report"}, &te.room)
	for _, n := range names {
		var a store.Agent
		e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": n, "provider": "opencode"}, &a)
		e.do("PUT", "/api/rooms/"+te.room.ID+"/agents/"+a.ID, nil, nil)
		te.agents[n] = a
	}
	return te
}

// tool calls a bot tool for a running turn and returns the JSON answer.
func (te *taskEnv) tool(turnID, name, args string) string {
	te.t.Helper()
	res := te.raw("POST", "/api/daemon/turns/"+turnID+"/tools/"+name, te.token, args)
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

func (te *taskEnv) done(turnID, text string) {
	te.daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: turnID, Text: text})
}

// waitBody waits for a room message containing text.
func (te *taskEnv) waitBody(text string) {
	te.t.Helper()
	te.waitMessage(te.room.ID, func(ms []store.Message) bool {
		for _, m := range ms {
			if strings.Contains(m.Body, text) {
				return true
			}
		}
		return false
	})
}

func (te *taskEnv) tasks() []store.Task {
	var ts []store.Task
	te.do("GET", "/api/rooms/"+te.room.ID+"/tasks", nil, &ts)
	return ts
}

// waitTask waits for a task to reach a status.
func (te *taskEnv) waitTask(num int, status string) store.Task {
	te.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		for _, t := range te.tasks() {
			if t.Num == num && t.Status == status {
				return t
			}
		}
		if time.Now().After(deadline) {
			te.t.Fatalf("#%d never became %s: %+v", num, status, te.tasks())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestTaskHandOff is M11's "done when": a planner splits work into two
// tasks for two agents, and the second starts on its own when the first is
// done.
func TestTaskHandOff(t *testing.T) {
	te := newTaskEnv(t, "Planner", "Researcher", "Writer")
	te.do("POST", "/api/rooms/"+te.room.ID+"/messages", map[string]string{"body": "@Planner plan: research X, then write a report"}, nil)
	plan := te.daemon.expectStart()
	if plan.Agent.Name != "Planner" || !plan.Tools {
		t.Fatalf("planner start %+v", plan)
	}
	if out := te.tool(plan.TurnID, "task_create", `{"title":"Research X","detail":"Collect sources","assignee":"Researcher"}`); !strings.Contains(out, "Created #1") {
		t.Fatalf("create #1: %s", out)
	}
	research := te.daemon.expectStart()
	if research.Agent.Name != "Researcher" || !strings.Contains(research.Prompt, "task #1: Research X") || !strings.Contains(research.Prompt, "Collect sources") {
		t.Fatalf("researcher start %+v", research)
	}
	if out := te.tool(plan.TurnID, "task_create", `{"title":"Write the report","assignee":"@writer","depends_on":[1]}`); !strings.Contains(out, "Created #2") {
		t.Fatalf("create #2: %s", out)
	}
	// Refused: a dependency cycle and a non-member.
	if out := te.tool(plan.TurnID, "task_update", `{"task":1,"status":"todo"}`); !strings.Contains(out, "Updated") {
		t.Fatalf("plain update: %s", out)
	}
	if code := te.do("PATCH", "/api/rooms/"+te.room.ID+"/tasks/1", map[string]any{"deps": []int{2}}, nil); code != http.StatusBadRequest {
		t.Fatalf("cycle accepted: %d", code)
	}
	if out := te.tool(plan.TurnID, "task_create", `{"title":"x","assignee":"Nobody"}`); !strings.Contains(out, "not a member") {
		t.Fatalf("non-member: %s", out)
	}
	te.done(plan.TurnID, "Planned #1 and #2.")
	te.waitMessage(te.room.ID, func(ms []store.Message) bool {
		for _, m := range ms {
			if m.AuthorName == "Planner" && m.Status == store.StatusComplete {
				return true
			}
		}
		return false
	})

	// Setting #1 back to todo above made the researcher's wake a new one:
	// it is merged into the researcher's waiting turn, not a second one.
	if out := te.tool(research.TurnID, "task_update", `{"task":1,"status":"done"}`); !strings.Contains(out, "needs a result") {
		t.Fatalf("done without result: %s", out)
	}
	te.tool(research.TurnID, "task_update", `{"task":1,"status":"done","result":"Sources in research.md"}`)
	write := te.daemon.expectStart()
	if write.Agent.Name != "Writer" || !strings.Contains(write.Prompt, "task #2: Write the report") || !strings.Contains(write.Prompt, "Result of #1 Research X (by @Researcher): Sources in research.md") {
		t.Fatalf("writer start %+v\n%s", write, write.Prompt)
	}
	te.done(research.TurnID, "Done with #1.")
	te.waitTask(2, store.TaskDoing)
	te.tool(write.TurnID, "task_update", `{"task":2,"status":"done","result":"report.md"}`)
	te.done(write.TurnID, "The report is in report.md.")
	te.waitBody("All 2 tasks on the board are done.")
	// The researcher's second wake for #1 was dropped: #1 was done by then.
	te.daemon.expectNothing()
	te.waitBody("#1 → @Researcher: Research X")
	te.waitBody("#2 → @Writer: Write the report")
	ts := te.tasks()
	if len(ts) != 2 || ts[0].Status != store.TaskDone || ts[1].Status != store.TaskDone || ts[1].Result != "report.md" {
		t.Fatalf("board %+v", ts)
	}

	// tasks.md in the room memory folder.
	res := te.raw("GET", "/api/daemon/rooms/"+te.room.ID+"/memory", te.token, "")
	b, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(b), "#2 Write the report") {
		t.Fatalf("tasks.md: %s", b)
	}
}

// TestTaskTurnOutcomes: a turn that ends without updating its task is
// reported; one that fails blocks it.
func TestTaskTurnOutcomes(t *testing.T) {
	te := newTaskEnv(t, "Ada")
	ada := te.agents["Ada"]
	var task store.Task
	if code := te.do("POST", "/api/rooms/"+te.room.ID+"/tasks", map[string]any{"title": "Summarize", "assignee_id": ada.ID}, &task); code != 201 {
		t.Fatalf("create: %d", code)
	}
	start := te.daemon.expectStart()
	te.waitTask(1, store.TaskDoing)
	te.done(start.TurnID, "Here is a summary.")
	te.waitBody("@Ada finished without updating #1.")

	// Back to todo: woken again; this time the reply fails.
	te.do("PATCH", "/api/rooms/"+te.room.ID+"/tasks/1", map[string]any{"status": "todo"}, nil)
	start = te.daemon.expectStart()
	te.daemon.send(protocol.TypeTurnFailed, protocol.TurnFailed{TurnID: start.TurnID, Code: protocol.CodeProviderError, Message: "signed out"})
	blocked := te.waitTask(1, store.TaskBlocked)
	if blocked.Error != "signed out" {
		t.Fatalf("blocked %+v", blocked)
	}
	te.waitBody("#1 is blocked")
}

// TestAgyTaskSettledByReply: an agy agent has no task tools, so its prompt
// says its reply is the result, and the reply settles the task.
func TestAgyTaskSettledByReply(t *testing.T) {
	te := newTaskEnv(t)
	var bea store.Agent
	te.do("POST", "/api/agents", map[string]string{"computer_id": te.computer, "name": "Bea", "provider": "agy"}, &bea)
	te.do("PUT", "/api/rooms/"+te.room.ID+"/agents/"+bea.ID, nil, nil)
	te.do("POST", "/api/rooms/"+te.room.ID+"/tasks", map[string]any{"title": "Summarize", "assignee_id": bea.ID}, nil)
	start := te.daemon.expectStart()
	if strings.Contains(start.Prompt, "task_update") || !strings.Contains(start.Prompt, "Your reply is the task's result") {
		t.Fatalf("prompt:\n%s", start.Prompt)
	}
	te.done(start.TurnID, "Wrote summary.md.")
	if done := te.waitTask(1, store.TaskDone); done.Result != "Wrote summary.md." {
		t.Fatalf("done %+v", done)
	}

	te.do("PATCH", "/api/rooms/"+te.room.ID+"/tasks/1", map[string]any{"status": "todo"}, nil)
	start = te.daemon.expectStart()
	te.done(start.TurnID, "BLOCKED: the source file is missing.")
	if blocked := te.waitTask(1, store.TaskBlocked); blocked.Result != "the source file is missing." {
		t.Fatalf("blocked %+v", blocked)
	}
}

// TestRoomBudget: self-started turns pause at the cap until the owner
// writes.
func TestRoomBudget(t *testing.T) {
	te := newTaskEnv(t, "Ada", "Bob")
	te.dispatch.AutoTurns = 2
	ada, bob := te.agents["Ada"], te.agents["Bob"]
	// Three tasks in a chain alternate between Ada and Bob.
	for i, a := range []store.Agent{ada, bob, ada} {
		body := map[string]any{"title": fmt.Sprintf("step %d", i+1), "assignee_id": a.ID}
		if i > 0 {
			body["deps"] = []int{i}
		}
		te.do("POST", "/api/rooms/"+te.room.ID+"/tasks", body, nil)
	}
	s1 := te.daemon.expectStart()
	te.tool(s1.TurnID, "task_update", `{"task":1,"status":"done","result":"ok"}`)
	te.done(s1.TurnID, "1")
	s2 := te.daemon.expectStart()
	te.tool(s2.TurnID, "task_update", `{"task":2,"status":"done","result":"ok"}`)
	te.done(s2.TurnID, "2")
	te.waitBody("Paused: agents started 2 replies")
	if ts := te.tasks(); ts[2].Status != store.TaskTodo {
		t.Fatalf("#3 should wait: %+v", ts[2])
	}
	// The owner writes: the board continues.
	te.do("POST", "/api/rooms/"+te.room.ID+"/messages", map[string]string{"body": "go on"}, nil)
	s3 := te.daemon.expectStart()
	if !strings.Contains(s3.Prompt, "task #3") {
		t.Fatalf("after the owner wrote: %s", s3.Prompt)
	}
}

// TestTaskHandOffMention: a turn that hands a task to an agent and then
// addresses that agent in its reply ("@Writer, #2 is ready") wakes it once,
// for the task, not a second time for the mention.
func TestTaskHandOffMention(t *testing.T) {
	te := newTaskEnv(t, "Lead", "Writer")
	te.do("POST", "/api/rooms/"+te.room.ID+"/messages", map[string]string{"body": "@Lead make #1 for you, #2 after it for the writer, and do #1"}, nil)
	lead := te.daemon.expectStart()
	te.tool(lead.TurnID, "task_create", `{"title":"Outline","assignee":"Lead"}`)
	te.tool(lead.TurnID, "task_create", `{"title":"Draft","assignee":"Writer","depends_on":[1]}`)
	te.tool(lead.TurnID, "task_update", `{"task":1,"status":"done","result":"outline.md"}`)
	write := te.daemon.expectStart()
	if write.Agent.Name != "Writer" || !strings.Contains(write.Prompt, "task #2: Draft") {
		t.Fatalf("writer start %+v", write)
	}
	te.done(lead.TurnID, "Board set up and #1 is done. @Writer, task #2 is ready for you.")
	te.waitBody("task #2 is ready for you")
	te.tool(write.TurnID, "task_update", `{"task":2,"status":"done","result":"draft.md"}`)
	te.done(write.TurnID, "The draft is in draft.md.")
	te.waitBody("All 2 tasks on the board are done.")
	// Neither the Writer (mentioned) nor the Lead (its done #1) runs again.
	te.daemon.expectNothing()
}
