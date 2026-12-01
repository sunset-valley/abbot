package dispatch

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// A message queues behind a reply in progress; an interrupting one stops
// that reply and the agent answers as soon as the daemon confirms.
func TestPostOwnerInterrupting(t *testing.T) {
	e := newCompactEnv(t)
	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada first")
	first := e.last()

	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada queued")
	if len(e.conn.starts) != 1 || len(e.conn.cancels) != 0 {
		t.Fatalf("a plain message waits: starts %d cancels %v", len(e.conn.starts), e.conn.cancels)
	}

	e.d.PostOwnerInterrupting(e.ctx, e.room.ID, "@Ada stop, do this")
	if len(e.conn.cancels) != 1 || e.conn.cancels[0] != first.TurnID {
		t.Fatalf("cancels: %v", e.conn.cancels)
	}
	if len(e.conn.starts) != 1 {
		t.Fatal("the next reply started before the daemon stopped the first")
	}

	raw, _ := json.Marshal(protocol.TurnFailed{TurnID: first.TurnID, Code: protocol.CodeCancelled})
	e.d.HandleFrame(e.computer, protocol.Envelope{Type: protocol.TypeTurnFailed, Data: raw})
	next := e.last()
	if next.TurnID == first.TurnID || len(e.conn.starts) != 2 {
		t.Fatalf("one reply follows: %d starts", len(e.conn.starts))
	}
	for _, want := range []string{"@Ada queued", "@Ada stop, do this"} {
		if !strings.Contains(next.Prompt, want) {
			t.Fatalf("prompt misses %q:\n%s", want, next.Prompt)
		}
	}

	// With nothing running, interrupting is just sending.
	e.done(next.TurnID, "ses_1", "ok", 1000)
	e.d.PostOwnerInterrupting(e.ctx, e.room.ID, "@Ada again")
	if len(e.conn.cancels) != 1 || len(e.conn.starts) != 3 {
		t.Fatalf("idle: starts %d cancels %v", len(e.conn.starts), e.conn.cancels)
	}
}
