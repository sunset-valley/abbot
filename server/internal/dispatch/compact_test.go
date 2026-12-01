package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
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

type compactEnv struct {
	t        *testing.T
	ctx      context.Context
	st       *store.Store
	d        *Dispatcher
	conn     *recordConn
	computer string
	agent    store.Agent
	room     store.Room
}

func newCompactEnv(t *testing.T) *compactEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	d := New(st, hub.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	code, _, _ := st.CreatePairingCode(ctx, time.Minute)
	computer, _, _ := st.RedeemPairingCode(ctx, code, "mini")
	conn := &recordConn{}
	d.Connect(computer.ID, conn)
	agent, _ := st.CreateAgent(ctx, store.Agent{ComputerID: computer.ID, Name: "Ada", Provider: "opencode"})
	room, _ := st.CreateRoom(ctx, "Plans")
	st.AddRoomAgent(ctx, room.ID, agent.ID)
	if err := SaveContext(ctx, st, ContextConfig{Messages: 30, TokenLimit: 400_000}); err != nil {
		t.Fatal(err)
	}
	return &compactEnv{t: t, ctx: ctx, st: st, d: d, conn: conn, computer: computer.ID, agent: agent, room: room}
}

func (e *compactEnv) last() protocol.TurnStart {
	e.t.Helper()
	if len(e.conn.starts) == 0 {
		e.t.Fatal("no turn started")
	}
	return e.conn.starts[len(e.conn.starts)-1]
}

func (e *compactEnv) done(turnID, session, text string, input int) {
	raw, _ := json.Marshal(protocol.TurnDone{TurnID: turnID, Session: session, Text: text,
		Usage: json.RawMessage(fmt.Sprintf(`{"input_tokens":%d,"output_tokens":10}`, input))})
	e.d.HandleFrame(e.computer, protocol.Envelope{Type: protocol.TypeTurnDone, Data: raw})
}

func (e *compactEnv) failed(turnID string) {
	raw, _ := json.Marshal(protocol.TurnFailed{TurnID: turnID, Code: "provider_error", Message: "boom"})
	e.d.HandleFrame(e.computer, protocol.Envelope{Type: protocol.TypeTurnFailed, Data: raw})
}

func (e *compactEnv) state() store.AgentRoomState {
	st, err := e.st.GetAgentRoomState(e.ctx, e.agent.ID, e.room.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

// A reply that reaches the limit compacts its session: the agent summarizes
// it in that session while new mentions wait, and its next reply starts a
// new session from the summary and the last ten messages.
func TestCompactAtLimit(t *testing.T) {
	e := newCompactEnv(t)
	for i := 1; i <= 25; i++ {
		e.st.InsertMessage(e.ctx, store.Message{RoomID: e.room.ID, AuthorKind: "owner", AuthorName: "owner", Body: fmt.Sprintf("old %d", i), Status: store.StatusComplete})
	}
	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada go")
	e.done(e.last().TurnID, "ses_1", "small reply", 1000)
	if s := e.state(); s.ProviderSession != "ses_1" {
		t.Fatalf("a small reply keeps its session: %+v", s)
	}

	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada more")
	reply := e.last()
	if reply.Session != "ses_1" {
		t.Fatalf("resumes: %+v", reply)
	}
	e.done(reply.TurnID, "ses_1", "big reply", 400_000)

	compact := e.last()
	if compact.TurnID == reply.TurnID || compact.Session != "ses_1" || !strings.Contains(compact.Prompt, "<summary>") || !compact.Tools {
		t.Fatalf("compaction turn: %+v", compact)
	}
	ctxs, _ := e.d.ConversationContext(e.ctx, e.room.ID)
	if len(ctxs) != 1 || !ctxs[0].Compacting || ctxs[0].Session {
		t.Fatalf("context while compacting: %+v", ctxs)
	}

	// A mention during compaction waits for it.
	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada while compacting")
	if e.last().TurnID != compact.TurnID {
		t.Fatal("a reply started during compaction")
	}

	e.done(compact.TurnID, "ses_1", "Saving memory first.\n\n<summary>\nWe planned the garden.\n</summary>", 401_000)
	s := e.state()
	if s.ProviderSession != "" || s.Summary != "We planned the garden." {
		t.Fatalf("after compaction: %+v", s)
	}
	next := e.last()
	if next.TurnID == compact.TurnID || next.Session != "" {
		t.Fatalf("the waiting reply starts a new session: %+v", next)
	}
	if !strings.Contains(next.Prompt, "We planned the garden.") || !strings.Contains(next.Prompt, "@Ada while compacting") {
		t.Fatalf("new session prompt: %q", next.Prompt)
	}
	if got := strings.Count(next.Prompt, "\nowner: ") + strings.Count(next.Prompt, "\nAda: "); got != CompactKeep {
		t.Fatalf("new session got %d messages, want %d:\n%s", got, CompactKeep, next.Prompt)
	}
	if strings.Contains(next.Prompt, "old 20") {
		t.Fatal("older messages are only in the summary")
	}
	// The summary messages do not show in the room.
	msgs, _ := e.st.MessagesAfter(e.ctx, e.room.ID, 0, 100)
	for _, m := range msgs {
		if strings.Contains(m.Body, "garden") {
			t.Fatalf("summary leaked into the room: %q", m.Body)
		}
	}

	// "New session" starts over without the summary.
	if err := e.d.ResetSession(e.ctx, e.agent.ID, e.room.ID); err != nil {
		t.Fatal(err)
	}
	if s := e.state(); s.Summary != "" {
		t.Fatalf("reset keeps the summary: %+v", s)
	}
}

// A compaction that fails still drops the full session, keeping the older
// summary, so the agent is never stuck.
func TestCompactFailureDropsSession(t *testing.T) {
	e := newCompactEnv(t)
	e.st.SetAgentRoomSummary(e.ctx, e.agent.ID, e.room.ID, "earlier summary")
	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada go")
	e.done(e.last().TurnID, "ses_1", "big reply", 500_000)
	compact := e.last()
	if !strings.Contains(compact.Prompt, "<summary>") {
		t.Fatalf("no compaction: %+v", compact)
	}
	e.failed(compact.TurnID)
	if s := e.state(); s.ProviderSession != "" || s.Summary != "earlier summary" {
		t.Fatalf("after a failed compaction: %+v", s)
	}
	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada again")
	if n := e.last(); n.Session != "" || !strings.Contains(n.Prompt, "earlier summary") {
		t.Fatalf("next reply: %+v", n)
	}
}

func TestCompactSummary(t *testing.T) {
	cases := map[string]string{
		"<summary>a</summary>":                           "a",
		"narration\n<summary>\n b \n</summary>\ntrail":   "b",
		"<summary>x</summary> then <summary>y</summary>": "y",
		"no tags at all":                                 "no tags at all",
		"<summary>unterminated":                          "unterminated",
		"":                                               "",
	}
	for in, want := range cases {
		if got := compactSummary(in); got != want {
			t.Errorf("compactSummary(%q) = %q, want %q", in, got, want)
		}
	}
}

// "New session" during a compaction stops it: the waiting reply starts at
// once without a summary, and the late summary is ignored.
func TestResetDuringCompaction(t *testing.T) {
	e := newCompactEnv(t)
	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada go")
	e.done(e.last().TurnID, "ses_1", "big reply", 500_000)
	compact := e.last()
	if _, err := e.d.CallTool(e.ctx, e.computer, compact.TurnID, "routine_list", nil); err == nil {
		t.Fatal("tools run during compaction")
	}
	e.d.PostOwnerMessage(e.ctx, e.room.ID, "@Ada waiting")
	if err := e.d.ResetSession(e.ctx, e.agent.ID, e.room.ID); err != nil {
		t.Fatal(err)
	}
	next := e.last()
	if next.TurnID == compact.TurnID || next.Session != "" || strings.Contains(next.Prompt, "<summary>") {
		t.Fatalf("after reset: %+v", next)
	}
	e.done(compact.TurnID, "ses_1", "<summary>late</summary>", 1000)
	if s := e.state(); s.Summary != "" {
		t.Fatalf("a late summary was kept: %+v", s)
	}
	e.done(next.TurnID, "ses_2", "fine", 1000)
	if s := e.state(); s.ProviderSession != "ses_2" {
		t.Fatalf("the new session was dropped: %+v", s)
	}
}
