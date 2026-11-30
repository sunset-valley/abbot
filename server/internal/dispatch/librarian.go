package dispatch

import (
	"slices"

	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// LibrarianProfile is how a librarian job runs on one provider. The
// librarian reads a batch of messages and edits Markdown pages: it runs
// often and needs care more than depth, so each provider's default is a
// cheaper model with low reasoning effort.
type LibrarianProfile struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

// LibrarianDefaults are the profiles per provider, set on the server.
var LibrarianDefaults = map[string]LibrarianProfile{
	"agy":    {Model: "gemini-3.8-flash-medium"}, // effort is part of agy's model ID
	"claude": {Model: "haiku"},
	"codex":  {Model: "gpt-5.6-luna", Effort: "low"},
}

// LibrarianFor returns how the agent runs as the librarian on its computer:
// its provider's default profile, falling back to the agent's own model when
// the computer does not offer the default one.
func LibrarianFor(agent store.Agent, computer store.Computer) LibrarianProfile {
	p, ok := LibrarianDefaults[agent.Provider]
	if !ok {
		return LibrarianProfile{Model: agent.Model}
	}
	for _, ps := range computer.Providers {
		if ps.Name != agent.Provider {
			continue
		}
		if len(ps.Models) > 0 && !slices.ContainsFunc(ps.Models, func(m protocol.Model) bool { return m.ID == p.Model }) {
			p.Model = agent.Model
		}
	}
	return p
}
