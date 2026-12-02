package api

import (
	"errors"
	"net/http"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// Mail discussions: the mail app's conversation with an agent about one
// email thread. Each is a DM-like room per agent and thread, hidden from the
// room list; its messages use the ordinary room routes.

type mailAgent struct {
	AgentID string `json:"agent_id"`
	Access  string `json:"access"` // store.AccessRead or store.AccessWrite
}

type mailDiscussions struct {
	ThreadID string `json:"thread_id"`
	// Agents are those granted the email's account: they can read it, and
	// with write access send from it.
	Agents []mailAgent `json:"agents"`
	// Rooms are the discussions already started, one per agent.
	Rooms []store.Room `json:"rooms"`
}

// mailThread looks up the cached message a discussion is about.
func (s *server) mailThread(w http.ResponseWriter, r *http.Request, connID, msgID string) (store.Connection, store.MailMessage, bool) {
	ctx := r.Context()
	conn, err := s.Store.GetConnection(ctx, connID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && conn.Kind != store.ConnGmail) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such Gmail connection")
		return conn, store.MailMessage{}, false
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return conn, store.MailMessage{}, false
	}
	m, err := s.Store.GetMail(ctx, connID, msgID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such message in the mail cache")
		return conn, m, false
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return conn, m, false
	}
	if m.ThreadID == "" {
		m.ThreadID = m.ID // Gmail gives every message a thread; be safe
	}
	return conn, m, true
}

// mailGrants lists the agents granted a connection, without the librarian.
func (s *server) mailGrants(r *http.Request, connID string) ([]mailAgent, error) {
	conns, err := s.Store.Connections(r.Context())
	if err != nil {
		return nil, err
	}
	lib := s.librarianID(r.Context())
	out := []mailAgent{}
	for _, c := range conns {
		if c.ID != connID {
			continue
		}
		for _, g := range c.Agents {
			if g.AgentID != lib {
				out = append(out, mailAgent{AgentID: g.AgentID, Access: g.Access})
			}
		}
	}
	return out, nil
}

func (s *server) mailDiscussions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	_, m, ok := s.mailThread(w, r, q.Get("connection"), q.Get("message"))
	if !ok {
		return
	}
	agents, err := s.mailGrants(r, m.ConnectionID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	rooms, err := s.Store.MailRooms(r.Context(), m.ConnectionID, m.ThreadID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, mailDiscussions{ThreadID: m.ThreadID, Agents: agents, Rooms: rooms})
}

type mailDiscussionRequest struct {
	ConnectionID string `json:"connection_id"`
	MessageID    string `json:"message_id"`
	AgentID      string `json:"agent_id"`
}

// startMailDiscussion returns the agent's discussion of the message's
// thread, starting it the first time.
func (s *server) startMailDiscussion(w http.ResponseWriter, r *http.Request) {
	var req mailDiscussionRequest
	if !decode(w, r, &req) {
		return
	}
	conn, m, ok := s.mailThread(w, r, req.ConnectionID, req.MessageID)
	if !ok {
		return
	}
	if s.refuseSystemAgent(w, r.Context(), req.AgentID) {
		return
	}
	agents, err := s.mailGrants(r, conn.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	granted := false
	for _, a := range agents {
		granted = granted || a.AgentID == req.AgentID
	}
	if !granted {
		writeError(w, http.StatusForbidden, "NOT_GRANTED",
			"this agent has no access to "+conn.Account+"; grant it in Settings → Gmail first")
		return
	}
	room, err := s.Store.MailRoom(r.Context(), req.AgentID, conn.ID, m.ThreadID, m.ID, dispatch.MailBrief(conn.Account, m))
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, room)
}
