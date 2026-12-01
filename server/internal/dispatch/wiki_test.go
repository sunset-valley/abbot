package dispatch

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

type recordConn struct {
	starts  []protocol.TurnStart
	cancels []string
}

func (c *recordConn) Send(typ string, data any) error {
	switch s := data.(type) {
	case protocol.TurnStart:
		c.starts = append(c.starts, s)
	case protocol.TurnCancel:
		c.cancels = append(c.cancels, s.TurnID)
	}
	return nil
}

// A librarian that fails every job (signed out, blocked) must not be retried
// on every tick, not even after "Remember now".
func TestWikiFailurePausesSchedule(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := New(st, hub.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	d.wikiCfg = WikiConfig{Idle: time.Hour, Count: 1, Every: time.Second, Timeout: time.Hour}

	code, _, _ := st.CreatePairingCode(ctx, time.Minute)
	computer, _, _ := st.RedeemPairingCode(ctx, code, "mini")
	conn := &recordConn{}
	d.Connect(computer.ID, conn)
	lib, _ := st.CreateAgent(ctx, store.Agent{ComputerID: computer.ID, Name: "Lib", Provider: "opencode"})
	st.SetMeta(ctx, MetaLibrarian, lib.ID)
	for _, name := range []string{"A", "B"} {
		r, _ := st.CreateRoom(ctx, name)
		d.PostOwnerMessage(ctx, r.ID, "a fact in "+name)
	}

	fail := func() {
		s := conn.starts[len(conn.starts)-1]
		raw, _ := json.Marshal(protocol.TurnFailed{TurnID: s.TurnID, Code: "provider_error", Message: "blocked"})
		d.HandleFrame(computer.ID, protocol.Envelope{Type: protocol.TypeTurnFailed, Data: raw})
	}
	if reason := d.WikiTick(ctx, true); reason != "" {
		t.Fatalf("Remember now: %q", reason)
	}
	fail()
	for i := 0; i < 3; i++ {
		d.WikiTick(ctx, false)
	}
	if len(conn.starts) != 1 {
		t.Fatalf("a failed job was retried %d times right away", len(conn.starts)-1)
	}
	// Organizing one room by hand still works.
	if reason := d.WikiIngestRoom(ctx, conn.starts[0].RoomID); reason != "" {
		t.Fatalf("Organize now: %q", reason)
	}
}

func TestWikiSummary(t *testing.T) {
	got := wikiSummary("I'll start by reading the index.\n\nNow let me apply the updates.\n\nUpdated people/owner.md\nand index.md.")
	if got != "Updated people/owner.md and index.md." {
		t.Fatalf("summary %q", got)
	}
	long := wikiSummary(strings.Repeat("字", 300))
	if r := []rune(long); len(r) != wikiSummaryLen || r[len(r)-1] != '…' {
		t.Fatalf("long summary has %d runes", len(r))
	}
	if wikiSummary("No changes") != "No changes" || wikiSummary("") != "" {
		t.Fatal("short summaries kept as is")
	}
}
