package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// ErrNotRetryable is a message that is not an agent's failed reply.
var ErrNotRetryable = errors.New("not a failed reply")

// Retry asks the agent of a failed reply to answer again. A failed turn
// never moved the agent's place in the conversation, so the new turn reads
// the same messages the failed one did. A failed reply that wrote nothing
// is hidden, so trying again leaves one reply in the conversation, not a
// row of failures; one that got partway stays as it is.
//
// The tasks the failed turn was working on, which its failure left blocked,
// go back to the agent with the new turn.
//
// A routine's failed run is not a reply: the routine runs it again. While
// the agent is replying in the conversation, Retry returns ErrAgentBusy.
func (d *Dispatcher) Retry(ctx context.Context, messageID string) error {
	m, err := d.store.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	if m.AuthorKind != "agent" || m.AgentID == "" || m.Status != store.StatusFailed || m.RoutineID != "" {
		return ErrNotRetryable
	}
	room, err := d.store.GetRoom(ctx, m.RoomID)
	if err != nil {
		return err
	}
	if room.Archived {
		return ErrNotRetryable
	}
	// The agent must still be here: deleted or taken out of the room since,
	// it has no reply to give.
	if room.IsDM() {
		if room.AgentID != m.AgentID {
			return ErrNotRetryable
		}
	} else {
		agents, err := d.store.RoomAgents(ctx, room.ID)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(agents, func(a store.Agent) bool { return a.ID == m.AgentID }) {
			return ErrNotRetryable
		}
	}
	d.mu.Lock()
	_, busy := d.running[key(m.AgentID, m.RoomID)]
	d.mu.Unlock()
	if busy {
		return ErrAgentBusy
	}
	if m.Body == "" && len(m.Cards) == 0 && len(m.Files) == 0 && !m.Quiet {
		if err := d.store.SetMessageQuietTo(ctx, m.ID, true); err == nil {
			m.Quiet = true
			d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: m})
		}
	}
	d.wakeAgent(m.AgentID, m.RoomID, wake{hop: 1, mention: true, tasks: d.retryTasks(ctx, m)})
	return nil
}

// retryTasks puts the tasks the failed turn left blocked back to todo and
// returns them for the new turn to take up. A task the owner or an agent
// changed since (reassigned, reopened, done) is left as they set it.
func (d *Dispatcher) retryTasks(ctx context.Context, m store.Message) []string {
	if m.TurnID == "" {
		return nil
	}
	tasks, err := d.store.TurnTasks(ctx, m.TurnID)
	if err != nil {
		return nil
	}
	var ids []string
	for _, task := range tasks {
		if task.Status != store.TaskBlocked || task.AssigneeID != m.AgentID {
			continue
		}
		// Queued first, so WakeReady does not hand the task out a second
		// time once it reads todo.
		d.mu.Lock()
		d.queued[task.ID] = true
		delete(d.offlineNoted, task.ID)
		d.mu.Unlock()
		task.Status = store.TaskTodo
		task.Error = ""
		if _, err := d.store.SaveTask(ctx, task); err != nil {
			d.unqueue([]string{task.ID})
			continue
		}
		ids = append(ids, task.ID)
		d.postSystem(ctx, m.RoomID, fmt.Sprintf("#%d → @%s: %s (trying again)", task.Num, m.AuthorName, task.Title))
	}
	if len(ids) > 0 {
		d.publishTasks(m.RoomID)
	}
	return ids
}
