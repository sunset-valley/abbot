package dispatch

import (
	"context"
	"errors"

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
	if _, err := d.store.GetAgent(ctx, m.AgentID); err != nil {
		return ErrNotRetryable // the agent was deleted since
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
	d.wakeAgent(m.AgentID, m.RoomID, wake{hop: 1, mention: true})
	return nil
}
