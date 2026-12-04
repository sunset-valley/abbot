package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/sunset-valley/abbot/server/internal/store"
)

// How much context an agent's session carries, kept in the meta table.
const (
	MetaContextMessages   = "context_messages"
	MetaContextTokenLimit = "context_token_limit"
)

// ContextConfig bounds what one provider session carries.
//
// Messages is how many recent messages a new session is given. TokenLimit
// caps the session's context: what one model call is sent (the last call of
// a reply, input plus cache reads and writes). Once a reply ends with its
// context at the limit, the session is compacted (see compact.go): the agent
// organizes its memory and summarizes the session, and its next turn starts a
// new session with that summary and the last CompactKeep messages, so every
// call stays under a fixed size. It is checked between replies, so one long
// reply can still pass it before compaction. Zero turns the limit off.
type ContextConfig struct {
	Messages   int `json:"messages"`
	TokenLimit int `json:"token_limit"`
}

// DefaultContext is used until the owner changes it.
var DefaultContext = ContextConfig{Messages: 30, TokenLimit: 200_000}

// Validate reports a setting out of range.
func (c ContextConfig) Validate() error {
	if c.Messages < 1 || c.Messages > resumeHistory {
		return errors.New("messages must be 1 to " + strconv.Itoa(resumeHistory))
	}
	if c.TokenLimit != 0 && (c.TokenLimit < 10_000 || c.TokenLimit > 1_000_000) {
		return errors.New("token limit must be 0 (off) or 10000 to 1000000")
	}
	return nil
}

// LoadContext returns the saved settings, or the defaults for any unset.
func LoadContext(ctx context.Context, st *store.Store) ContextConfig {
	c := DefaultContext
	if v, err := st.GetMeta(ctx, MetaContextMessages); err == nil && v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.Messages = n
		}
	}
	if v, err := st.GetMeta(ctx, MetaContextTokenLimit); err == nil && v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.TokenLimit = n
		}
	}
	return c
}

// SaveContext stores valid settings.
func SaveContext(ctx context.Context, st *store.Store, c ContextConfig) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := st.SetMeta(ctx, MetaContextMessages, strconv.Itoa(c.Messages)); err != nil {
		return err
	}
	return st.SetMeta(ctx, MetaContextTokenLimit, strconv.Itoa(c.TokenLimit))
}

// Tokens is one reply's provider usage split by kind, the same way for
// every provider, summed over its model calls. Context is not summed: it is
// what the last call was sent.
type Tokens struct {
	Input      int `json:"input"`       // new input, not from the cache
	CacheRead  int `json:"cache_read"`  // input read from the prompt cache
	CacheWrite int `json:"cache_write"` // input written to the cache
	Output     int `json:"output"`      // reply text and tool calls
	Thinking   int `json:"thinking"`    // reasoning tokens
	Context    int `json:"context"`     // input of the last model call
}

// InputTotal is everything the reply sent to the model.
func (t Tokens) InputTotal() int { return t.Input + t.CacheRead + t.CacheWrite }

// Breakdown reads the usage botd reports for a reply (see the opencode
// provider): input_tokens excludes cache reads and writes.
func Breakdown(usage json.RawMessage) Tokens {
	var u struct {
		Input      int `json:"input_tokens"`
		Output     int `json:"output_tokens"`
		CacheRead  int `json:"cache_read_tokens"`
		CacheWrite int `json:"cache_creation_input_tokens"`
		Thinking   int `json:"thinking_tokens"`
		Context    int `json:"context_tokens"`
	}
	if len(usage) == 0 || json.Unmarshal(usage, &u) != nil {
		return Tokens{}
	}
	t := Tokens{Input: u.Input, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Output: u.Output, Thinking: u.Thinking, Context: u.Context}
	if t.Context == 0 {
		// Usage from a botd before context_tokens: only the sum is known.
		t.Context = t.InputTotal()
	}
	return t
}

// ContextTokens is the session's context after a turn: what its last model
// call was sent, cached input included.
func ContextTokens(usage json.RawMessage) int { return Breakdown(usage).Context }

// AgentContext is what an agent carries in one conversation.
type AgentContext struct {
	AgentID string `json:"agent_id"`
	// Session reports whether the agent's next reply resumes a session.
	Session bool `json:"session"`
	// Summary reports whether a new session starts from the summary of a
	// compacted one, and Compacting whether that summary is being written.
	Summary    bool `json:"summary"`
	Compacting bool `json:"compacting"`
	// Unseen is how many messages the agent has not been given yet.
	Unseen int `json:"unseen"`
	// LastInput is the context of its latest reply here (what its last
	// model call was sent), Last that reply's usage summed over its calls,
	// and LastAt when it finished.
	LastInput int       `json:"last_input"`
	Last      Tokens    `json:"last"`
	LastAt    time.Time `json:"last_at,omitzero"`
	Running   bool      `json:"running"`
}

// ConversationContext reports each member agent's context in a room or DM.
func (d *Dispatcher) ConversationContext(ctx context.Context, roomID string) ([]AgentContext, error) {
	agents, err := d.store.RoomAgents(ctx, roomID)
	if err != nil {
		return nil, err
	}
	out := make([]AgentContext, 0, len(agents))
	for _, a := range agents {
		st, err := d.store.GetAgentRoomState(ctx, a.ID, roomID)
		if err != nil {
			return nil, err
		}
		unseen, err := d.store.CountMessagesAfter(ctx, roomID, st.LastSeenSeq, a.ID)
		if err != nil {
			return nil, err
		}
		usage, at, err := d.store.LastTurnUsage(ctx, a.ID, roomID)
		if err != nil {
			return nil, err
		}
		d.mu.Lock()
		t, running := d.running[key(a.ID, roomID)]
		compacting := running && t.compact
		d.mu.Unlock()
		out = append(out, AgentContext{
			AgentID: a.ID, Session: st.ProviderSession != "" && !compacting, Unseen: unseen,
			Summary: st.Summary != "", Compacting: compacting,
			LastInput: ContextTokens(usage), Last: Breakdown(usage), LastAt: at, Running: running,
		})
	}
	return out, nil
}

// ResetSession makes the agent's next reply in the room start a new session
// with the recent messages, without the summary of an earlier compacted one.
// A reply running now finishes in its old session, which is then dropped.
func (d *Dispatcher) ResetSession(ctx context.Context, agentID, roomID string) error {
	d.mu.Lock()
	t := d.running[key(agentID, roomID)]
	if t != nil {
		t.reset = true
	}
	d.mu.Unlock()
	if t != nil && t.compact {
		// Its summary is not wanted: stop it so the next reply need not wait.
		defer d.stopCompact(t, "the owner started a new session")
	}
	st, err := d.store.GetAgentRoomState(ctx, agentID, roomID)
	if err != nil {
		return err
	}
	st.ProviderSession = ""
	if err := d.store.SaveAgentRoomState(ctx, agentID, roomID, st); err != nil {
		return err
	}
	return d.store.SetAgentRoomSummary(ctx, agentID, roomID, "")
}
