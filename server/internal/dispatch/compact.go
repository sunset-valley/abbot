package dispatch

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// Compaction. Once a reply's input reaches the context limit, the agent's
// session is compacted before its next reply: one more turn in the old
// session organizes the agent's memory and writes a summary, the librarian
// organizes the conversation into the shared wiki, and the next reply starts
// a new session with that summary and only the last CompactKeep messages
// word for word.

// EventContextChanged tells clients an agent's context in a room changed
// outside a reply: compaction started or finished.
const EventContextChanged = "context.changed"

// CompactKeep is how many recent messages a session started from a summary
// is given word for word.
const CompactKeep = 10

// maxSummary caps a stored summary, in characters.
const maxSummary = 24_000

// compactTimeout bounds a compaction: it has no message, so the owner has no
// Stop button, and the agent's next reply waits for it.
const compactTimeout = 10 * time.Minute

// CompactPrompt asks the agent, in the session about to end, to organize its
// memory and summarize the session for the next one. A mail discussion has
// no memory, so it only summarizes.
func CompactPrompt(dm, mail bool) string {
	where := "this room"
	if dm {
		where = "this conversation"
	}
	n := strconv.Itoa(CompactKeep)
	holds := "your instructions, your memory, the summary you write now"
	steps := "1. Organize your memory first. Write to your own memory folder what later conversations should know from this session " +
		"(the owner's preferences, lessons, decisions and their reasons), merging it into the pages already there, and keep index.md " +
		"listing every page. Leave out what only matters to this conversation; that goes in the summary. Never write secrets.\n" +
		"2. Then write the summary your next session continues from:\n"
	if mail {
		holds = "your instructions, the email's details, the summary you write now"
		steps = "Write the summary your next session continues from:\n"
	}
	return "Your context is nearly full, so this session is being compacted. It ends after this reply, and your next reply in " + where +
		" starts a new session that holds only " + holds + ", and the last " + n +
		" messages word for word.\n\n" +
		"This is not a reply to anyone: nobody in the conversation sees it. Do not ask questions and do not start new work.\n\n" +
		steps +
		"- what the owner wants and where the work stands;\n" +
		"- decisions made and why, and what was ruled out;\n" +
		"- what you promised or still have to do, and open questions;\n" +
		"- files you made or rely on, by their relative path;\n" +
		"- facts from tool results, pages and files you would otherwise have to look up again;\n" +
		"- who is who, if others take part.\n" +
		"Leave out small talk and what the last " + n + " messages will show anyway. Be specific and dense, at most about 1500 words, " +
		"in the language the owner writes in.\n\n" +
		"Reply with only the summary, between <summary> and </summary>.\n"
}

// compactSummary takes the summary out of a compaction reply. Some providers
// send their narration as reply text first, so the last <summary> block
// wins; a reply without one is taken whole.
func compactSummary(text string) string {
	s := text
	if i := strings.LastIndex(s, "<summary>"); i >= 0 {
		s = s[i+len("<summary>"):]
		if j := strings.Index(s, "</summary>"); j >= 0 {
			s = s[:j]
		}
	}
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxSummary {
		s = strings.TrimSpace(string(r[:maxSummary-1])) + "…"
	}
	return s
}

// compact hands the finished reply t's place to a compaction turn in the
// same session, so a wake arriving meanwhile waits for the summary. It
// returns false when compaction cannot start; t is then still running and
// the caller releases it.
func (d *Dispatcher) compact(t *turn, session string) bool {
	ctx := context.Background()
	agent, err := d.store.GetAgent(ctx, t.agentID)
	if err != nil {
		return false
	}
	room, err := d.store.GetRoom(ctx, t.roomID)
	if err != nil {
		return false
	}
	c := &turn{
		id: ids.New("turn"), key: t.key, agentID: t.agentID, roomID: t.roomID,
		computerID: agent.ComputerID, session: session, compact: true, upToSeq: t.upToSeq,
	}
	d.mu.Lock()
	conn := d.conns[agent.ComputerID]
	if conn == nil || d.byID[t.id] != t {
		d.mu.Unlock()
		return false
	}
	delete(d.byID, t.id)
	d.running[t.key] = c
	d.byID[c.id] = c
	d.mu.Unlock()
	d.unqueue(t.tasks) // as release would
	d.logger.Info("dispatch.compact_started", "turn_id", c.id, "agent_id", c.agentID, "room_id", c.roomID)
	d.contextChanged(c.roomID)
	// Tools stay on as in the session's replies, so the resumed session's
	// tool definitions, and its prompt cache, are unchanged; CallTool
	// refuses them during compaction.
	err = conn.Send(protocol.TypeTurnStart, protocol.TurnStart{
		TurnID:  c.id,
		RoomID:  room.ID,
		Agent:   protocol.TurnAgent{ID: agent.ID, Name: agent.Name, Provider: agent.Provider, Model: agent.Model, Effort: EffortFor(ctx, d.store, agent)},
		Session: session,
		Prompt:  CompactPrompt(room.IsDM(), room.IsMail()),
		DM:      room.IsDM(),
		Mail:    room.IsMail(),
		Tools:   true,
	})
	if err != nil {
		d.compactFail(c, "could not reach the computer")
		return true
	}
	time.AfterFunc(compactTimeout, func() { d.stopCompact(c, "timed out") })
	return true
}

// stopCompact cancels a compaction still running and moves on without it.
func (d *Dispatcher) stopCompact(c *turn, reason string) {
	d.mu.Lock()
	conn := d.conns[c.computerID]
	running := d.byID[c.id] == c
	d.mu.Unlock()
	if !running {
		return
	}
	if conn != nil {
		conn.Send(protocol.TypeTurnCancel, protocol.TurnCancel{TurnID: c.id})
	}
	d.compactFail(c, reason)
}

// ending reports whether c is still running, so a late frame or timer
// does not act on a compaction already finished.
func (d *Dispatcher) ending(c *turn) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.byID[c.id] == c
}

// compactDone stores the summary and drops the old session.
func (d *Dispatcher) compactDone(c *turn, m protocol.TurnDone) {
	if !d.ending(c) {
		return
	}
	ctx := context.Background()
	d.mu.Lock()
	reset := c.reset
	d.mu.Unlock()
	summary := compactSummary(m.Text)
	if !reset && summary != "" {
		if err := d.store.SetAgentRoomSummary(ctx, c.agentID, c.roomID, summary); err != nil {
			d.logger.Error("dispatch.summary_failed", "turn_id", c.id, "error", err)
		}
	}
	d.logger.Info("dispatch.compact_done", "turn_id", c.id, "agent_id", c.agentID, "room_id", c.roomID,
		"summary_chars", len([]rune(summary)), "context_tokens", ContextTokens(m.Usage))
	if len(m.Files) > 0 {
		d.hub.Publish(hub.Event{Type: EventFilesChanged, Data: map[string]string{"room_id": c.roomID}})
	}
	d.dropSession(ctx, c.agentID, c.roomID)
	d.release(c)
	d.contextChanged(c.roomID)
}

// compactFail drops the old session anyway, so the agent is never stuck on
// a full one: its next session starts from the previous summary, if any,
// and the recent messages.
func (d *Dispatcher) compactFail(c *turn, reason string) {
	if !d.ending(c) {
		return
	}
	d.logger.Warn("dispatch.compact_failed", "turn_id", c.id, "agent_id", c.agentID, "room_id", c.roomID, "reason", reason)
	d.dropSession(context.Background(), c.agentID, c.roomID)
	d.release(c)
	d.contextChanged(c.roomID)
}

func (d *Dispatcher) contextChanged(roomID string) {
	d.hub.Publish(hub.Event{Type: EventContextChanged, Data: map[string]string{"room_id": roomID}})
}

// dropSession makes the agent's next reply in the room start a new session.
func (d *Dispatcher) dropSession(ctx context.Context, agentID, roomID string) {
	st, err := d.store.GetAgentRoomState(ctx, agentID, roomID)
	if err != nil {
		d.logger.Error("dispatch.state_failed", "agent_id", agentID, "room_id", roomID, "error", err)
		return
	}
	if st.ProviderSession == "" {
		return
	}
	st.ProviderSession = ""
	if err := d.store.SaveAgentRoomState(ctx, agentID, roomID, st); err != nil {
		d.logger.Error("dispatch.state_failed", "agent_id", agentID, "room_id", roomID, "error", err)
	}
}

// organizeMemory starts the librarian on the room, as "Organize now" does.
// It is skipped, and says why in the log, when no librarian is set, one is
// already working or the room's memory is off.
func (d *Dispatcher) organizeMemory(roomID string) {
	if reason := d.WikiIngestRoom(context.Background(), roomID); reason != "" {
		d.logger.Info("dispatch.organize_skipped", "room_id", roomID, "reason", reason)
	}
}

// freshHistory is what a new session is given: with a summary, the last
// CompactKeep messages, or every message the agent has not seen when more
// arrived; otherwise the owner's message setting.
func (d *Dispatcher) freshHistory(ctx context.Context, roomID, agentID string, st store.AgentRoomState) ([]store.Message, error) {
	if st.Summary == "" {
		return d.store.MessagesAfter(ctx, roomID, 0, LoadContext(ctx, d.store).Messages)
	}
	n := CompactKeep
	if unseen, err := d.store.CountMessagesAfter(ctx, roomID, st.LastSeenSeq, agentID); err == nil && unseen > n {
		n = min(unseen, resumeHistory)
	}
	return d.store.MessagesAfter(ctx, roomID, 0, n)
}
