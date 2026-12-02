package dispatch

import (
	"context"

	"github.com/sunset-valley/abbot/server/internal/store"
)

// Default reasoning efforts, used when an agent sets none. The librarian
// runs often over batches of messages and only files notes, so it thinks
// little; the mail agent and chat agents answer the owner directly.
const (
	LibrarianEffort = "low"
	MailEffort      = "medium"
	AgentEffort     = "medium"
)

// DefaultEffort is the effort an agent runs with when it sets none, by its
// role: the librarian, the mail agent or an ordinary agent.
func DefaultEffort(librarian, mail bool) string {
	switch {
	case librarian:
		return LibrarianEffort
	case mail:
		return MailEffort
	}
	return AgentEffort
}

// AgentDefaultEffort is DefaultEffort for the agent's current role.
func AgentDefaultEffort(ctx context.Context, s *store.Store, agentID string) string {
	lib, _ := s.GetMeta(ctx, MetaLibrarian)
	mail, _ := s.GetMeta(ctx, MetaMailAgent)
	return DefaultEffort(agentID != "" && agentID == lib, agentID != "" && agentID == mail)
}

// EffortFor is the effort the agent's turns run with: its own, or its
// role's default.
func EffortFor(ctx context.Context, s *store.Store, agent store.Agent) string {
	if agent.Effort != "" {
		return agent.Effort
	}
	return AgentDefaultEffort(ctx, s, agent.ID)
}

// LibrarianProfile is how a librarian job runs. The librarian reads a batch
// of messages and edits Markdown pages.
type LibrarianProfile struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

// LibrarianFor returns how the agent runs as the librarian: with its own
// model, and its own effort or the librarian's default. Pick a cheap model
// for the librarian agent, since it runs often.
func LibrarianFor(agent store.Agent) LibrarianProfile {
	effort := agent.Effort
	if effort == "" {
		effort = LibrarianEffort
	}
	return LibrarianProfile{Model: agent.Model, Effort: effort}
}
