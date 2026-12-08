package dispatch

import (
	"errors"
	"strings"
	"testing"

	"github.com/sunset-valley/abbot/server/internal/store"
)

// replies lists what agents wrote in the room, failed and hidden included.
func (e *compactEnv) replies() []store.Message {
	e.t.Helper()
	all, err := e.st.ListMessages(e.ctx, e.room.ID, 0, 50)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []store.Message
	for _, m := range all {
		if m.AuthorKind == "agent" {
			out = append(out, m)
		}
	}
	return out
}

// Trying a failed reply again runs a new turn over the same messages and
// hides the empty failure it replaces.
func TestRetry(t *testing.T) {
	e := newCompactEnv(t)
	owner, _ := e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada what is the plan?")
	first := e.last()
	e.failed(first.TurnID)

	msgs := e.replies()
	if len(msgs) != 1 || msgs[0].Status != store.StatusFailed {
		t.Fatalf("want one failed reply, got %+v", msgs)
	}
	failed := msgs[0]

	if err := e.d.Retry(e.ctx, owner.ID); !errors.Is(err, ErrNotRetryable) {
		t.Fatalf("an owner message: %v", err)
	}
	if err := e.d.Retry(e.ctx, "msg_none"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an unknown message: %v", err)
	}

	if err := e.d.Retry(e.ctx, failed.ID); err != nil {
		t.Fatal(err)
	}
	next := e.last()
	if len(e.conn.starts) != 2 || next.TurnID == first.TurnID {
		t.Fatalf("want a second turn, got %d starts", len(e.conn.starts))
	}
	if !strings.Contains(next.Prompt, "what is the plan?") {
		t.Fatalf("the new turn misses the owner's message:\n%s", next.Prompt)
	}
	if old, _ := e.st.GetMessage(e.ctx, failed.ID); !old.Quiet {
		t.Fatal("the empty failed reply still shows")
	}

	// One try at a time, and only a failed reply.
	if err := e.d.Retry(e.ctx, failed.ID); !errors.Is(err, ErrAgentBusy) {
		t.Fatalf("while replying: %v", err)
	}
	e.done(next.TurnID, "ses_1", "Here is the plan.", 1000)
	all := e.replies()
	reply := all[len(all)-1]
	if reply.Body != "Here is the plan." {
		t.Fatalf("reply: %+v", reply)
	}
	if err := e.d.Retry(e.ctx, reply.ID); !errors.Is(err, ErrNotRetryable) {
		t.Fatalf("a finished reply: %v", err)
	}
}

// With the computer offline the retry fails again, as one visible failure.
func TestRetryOffline(t *testing.T) {
	e := newCompactEnv(t)
	e.d.Disconnect(e.computer, e.conn)
	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada hello")
	msgs := e.replies()
	if len(msgs) != 1 || msgs[0].Status != store.StatusFailed {
		t.Fatalf("want one failed reply, got %+v", msgs)
	}
	if err := e.d.Retry(e.ctx, msgs[0].ID); err != nil {
		t.Fatal(err)
	}
	shown := 0
	first := msgs[0].ID
	msgs = e.replies()
	for _, m := range msgs {
		if !m.Quiet {
			shown++
			if m.Status != store.StatusFailed || m.ID == first {
				t.Fatalf("shown: %+v", m)
			}
		}
	}
	if shown != 1 {
		t.Fatalf("want one visible failure, got %d of %d", shown, len(msgs))
	}
}

// An agent taken out of the room since has no reply to try again.
func TestRetryRemovedAgent(t *testing.T) {
	e := newCompactEnv(t)
	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada hello")
	e.failed(e.last().TurnID)
	failed := e.replies()[0]
	if err := e.st.RemoveRoomAgent(e.ctx, e.room.ID, e.agent.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Retry(e.ctx, failed.ID); !errors.Is(err, ErrNotRetryable) {
		t.Fatalf("a removed agent: %v", err)
	}
	if len(e.conn.starts) != 1 {
		t.Fatalf("a turn started for a removed agent: %d", len(e.conn.starts))
	}
}

// A turn that failed while working on a task left it blocked; trying again
// hands the task back to the agent.
func TestRetryTask(t *testing.T) {
	e := newCompactEnv(t)
	task, err := e.st.CreateTask(e.ctx, store.Task{RoomID: e.room.ID, Title: "Draft the plan", AssigneeID: e.agent.ID, Status: store.TaskTodo, CreatedBy: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	e.d.WakeReady(e.ctx, e.room.ID)
	first := e.last()
	if !strings.Contains(first.Prompt, "You are working on task #1") {
		t.Fatalf("the first turn has no task:\n%s", first.Prompt)
	}
	e.failed(first.TurnID)
	if got, _ := e.st.GetTaskByID(e.ctx, task.ID); got.Status != store.TaskBlocked {
		t.Fatalf("after the failure the task is %s", got.Status)
	}

	if err := e.d.Retry(e.ctx, e.replies()[0].ID); err != nil {
		t.Fatal(err)
	}
	next := e.last()
	if len(e.conn.starts) != 2 || !strings.Contains(next.Prompt, "You are working on task #1") {
		t.Fatalf("the retry has no task (%d starts):\n%s", len(e.conn.starts), next.Prompt)
	}
	got, _ := e.st.GetTaskByID(e.ctx, task.ID)
	if got.Status != store.TaskDoing || got.TurnID != next.TurnID || got.Error != "" {
		t.Fatalf("task after the retry: %+v", got)
	}
	// Nothing hands the task out a second time.
	e.d.WakeReady(e.ctx, e.room.ID)
	if len(e.conn.starts) != 2 {
		t.Fatalf("the task was handed out again: %d starts", len(e.conn.starts))
	}
}

// A task someone settled since the failure stays as they left it.
func TestRetryTaskChangedSince(t *testing.T) {
	e := newCompactEnv(t)
	task, _ := e.st.CreateTask(e.ctx, store.Task{RoomID: e.room.ID, Title: "Draft the plan", AssigneeID: e.agent.ID, Status: store.TaskTodo, CreatedBy: "owner"})
	e.d.WakeReady(e.ctx, e.room.ID)
	e.failed(e.last().TurnID)
	blocked, _ := e.st.GetTaskByID(e.ctx, task.ID)
	blocked.Status = store.TaskCancelled
	if _, err := e.st.SaveTask(e.ctx, blocked); err != nil {
		t.Fatal(err)
	}

	if err := e.d.Retry(e.ctx, e.replies()[0].ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e.last().Prompt, "You are working on task") {
		t.Fatalf("a cancelled task came back:\n%s", e.last().Prompt)
	}
	if got, _ := e.st.GetTaskByID(e.ctx, task.ID); got.Status != store.TaskCancelled {
		t.Fatalf("task: %s", got.Status)
	}
}

// Tried again while the computer is offline, the task waits for it instead
// of staying blocked, free for the reconnect to hand out.
func TestRetryTaskOffline(t *testing.T) {
	e := newCompactEnv(t)
	task, _ := e.st.CreateTask(e.ctx, store.Task{RoomID: e.room.ID, Title: "Draft the plan", AssigneeID: e.agent.ID, Status: store.TaskTodo, CreatedBy: "owner"})
	e.d.WakeReady(e.ctx, e.room.ID)
	e.failed(e.last().TurnID)
	e.d.Disconnect(e.computer, e.conn)

	if err := e.d.Retry(e.ctx, e.replies()[0].ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.st.GetTaskByID(e.ctx, task.ID); got.Status != store.TaskTodo {
		t.Fatalf("offline, the task is %s", got.Status)
	}
	// Todo and no longer queued: the reconnect's WakeReady hands it out.
	e.d.mu.Lock()
	queued := e.d.queued[task.ID]
	e.d.mu.Unlock()
	if queued {
		t.Fatal("the task is still held by the failed retry")
	}
}
