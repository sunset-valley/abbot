package dispatch

import "github.com/sunset-valley/abbot/server/internal/store"

// LibrarianProfile is how a librarian job runs. The librarian reads a batch
// of messages and edits Markdown pages.
type LibrarianProfile struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

// LibrarianFor returns how the agent runs as the librarian: with its own
// model. Pick a cheap model for the librarian agent, since it runs often.
func LibrarianFor(agent store.Agent) LibrarianProfile {
	return LibrarianProfile{Model: agent.Model}
}
