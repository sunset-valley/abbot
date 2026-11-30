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
// caps the input tokens of one reply: once a reply's input reaches it, the
// session is not resumed and the agent's next turn starts a new session with
// the recent messages, so a long conversation does not resend its whole
// history on every reply. A reply's input is the sum over every model call
// it made (one per tool step), so it is larger than the context itself; the
// provider CLIs also compact their own sessions. Zero turns the limit off.
type ContextConfig struct {
	Messages   int `json:"messages"`
	TokenLimit int `json:"token_limit"`
}

// DefaultContext is used until the owner changes it.
var DefaultContext = ContextConfig{Messages: 30, TokenLimit: 400_000}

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
// every provider.
type Tokens struct {
	Input      int `json:"input"`       // new input, not from the cache
	CacheRead  int `json:"cache_read"`  // input read from the prompt cache
	CacheWrite int `json:"cache_write"` // input written to the cache (Claude)
	Output     int `json:"output"`      // reply text and tool calls
	Thinking   int `json:"thinking"`    // reasoning tokens
}

// InputTotal is everything the reply sent to the model.
func (t Tokens) InputTotal() int { return t.Input + t.CacheRead + t.CacheWrite }

// Breakdown normalizes raw provider usage. agy and Claude report cache reads
// (and Claude cache writes) apart from input_tokens; Codex's input_tokens
// includes its cached tokens, so they are taken out of Input.
func Breakdown(usage json.RawMessage) Tokens {
	var u struct {
		Input         int `json:"input_tokens"`
		Output        int `json:"output_tokens"`
		CacheRead     int `json:"cache_read_tokens"`           // agy
		Thinking      int `json:"thinking_tokens"`             // agy
		CacheReadIn   int `json:"cache_read_input_tokens"`     // claude
		CacheCreateIn int `json:"cache_creation_input_tokens"` // claude
		CachedInput   int `json:"cached_input_tokens"`         // codex, part of input_tokens
		Reasoning     int `json:"reasoning_output_tokens"`     // codex
	}
	if len(usage) == 0 || json.Unmarshal(usage, &u) != nil {
		return Tokens{}
	}
	return Tokens{
		Input:      max(0, u.Input-u.CachedInput),
		CacheRead:  u.CacheRead + u.CacheReadIn + u.CachedInput,
		CacheWrite: u.CacheCreateIn,
		Output:     u.Output,
		Thinking:   u.Thinking + u.Reasoning,
	}
}

// ContextTokens is how many input tokens a turn's provider usage reports,
// cached ones included.
func ContextTokens(usage json.RawMessage) int { return Breakdown(usage).InputTotal() }

// AgentContext is what an agent carries in one conversation.
type AgentContext struct {
	AgentID string `json:"agent_id"`
	// Session reports whether the agent's next reply resumes a session.
	Session bool `json:"session"`
	// Unseen is how many messages the agent has not been given yet.
	Unseen int `json:"unseen"`
	// LastInput is the input tokens of its latest reply here (all model
	// calls of that reply), and LastAt when that reply finished.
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
		_, running := d.running[key(a.ID, roomID)]
		d.mu.Unlock()
		out = append(out, AgentContext{
			AgentID: a.ID, Session: st.ProviderSession != "", Unseen: unseen,
			LastInput: ContextTokens(usage), Last: Breakdown(usage), LastAt: at, Running: running,
		})
	}
	return out, nil
}

// ResetSession makes the agent's next reply in the room start a new session
// with the recent messages. A reply running now finishes in its old session,
// which is then dropped.
func (d *Dispatcher) ResetSession(ctx context.Context, agentID, roomID string) error {
	d.mu.Lock()
	if t := d.running[key(agentID, roomID)]; t != nil {
		t.reset = true
	}
	d.mu.Unlock()
	st, err := d.store.GetAgentRoomState(ctx, agentID, roomID)
	if err != nil {
		return err
	}
	st.ProviderSession = ""
	return d.store.SaveAgentRoomState(ctx, agentID, roomID, st)
}
