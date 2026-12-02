package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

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
	// MailAgentID is the mail agent, set in Apps → Email; empty when unset.
	MailAgentID string `json:"mail_agent_id"`
	// Agents is the mail agent with its access to the email's account, or
	// empty when it has none (or there is no mail agent).
	Agents []mailAgent `json:"agents"`
	// Rooms is the mail agent's discussion of the thread, once started.
	Rooms []store.Room `json:"rooms"`
}

// mailApp is the mail app's own settings.
type mailApp struct {
	// AgentID is the mail agent: the system agent that discusses emails.
	AgentID string `json:"agent_id"`
}

// mailAgentID is the mail agent, or "" when unset or since deleted.
func (s *server) mailAgentID(ctx context.Context) (string, error) {
	id, err := s.Store.GetMeta(ctx, dispatch.MetaMailAgent)
	if err != nil || id == "" {
		return "", err
	}
	if _, err := s.Store.GetAgent(ctx, id); errors.Is(err, store.ErrNotFound) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return id, nil
}

func (s *server) getMailApp(w http.ResponseWriter, r *http.Request) {
	id, err := s.mailAgentID(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, mailApp{AgentID: id})
}

// setMailApp makes an agent the mail agent, or none when empty. Like the
// librarian it only does system work, so it must be in no room and not be
// the librarian; it needs the bot's tools to read mail, which agy lacks.
func (s *server) setMailApp(w http.ResponseWriter, r *http.Request) {
	var req mailApp
	if !decode(w, r, &req) {
		return
	}
	ctx := r.Context()
	if req.AgentID != "" {
		agent, err := s.Store.GetAgent(ctx, req.AgentID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "AGENT_NOT_FOUND", "no such agent")
			return
		} else if err != nil {
			writeInternal(w, s.Logger, err)
			return
		}
		if !dispatch.MailProvider(agent.Provider) {
			writeError(w, http.StatusBadRequest, "INVALID_PROVIDER", "the mail agent reads email with the bot's Gmail tools, which agy agents don't get; choose an OpenCode agent")
			return
		}
		if agent.ID == s.librarianID(ctx) {
			writeError(w, http.StatusConflict, "SYSTEM_AGENT", agent.Name+" is the librarian; create a separate agent for mail")
			return
		}
		if n, err := s.Store.AgentRoomCount(ctx, agent.ID); err != nil {
			writeInternal(w, s.Logger, err)
			return
		} else if n > 0 {
			writeError(w, http.StatusConflict, "AGENT_IN_ROOMS", agent.Name+" is in "+strconv.Itoa(n)+" room(s); remove it from them, or create a separate agent for mail")
			return
		}
	}
	if err := s.Store.SetMeta(ctx, dispatch.MetaMailAgent, req.AgentID); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.appChanged("mail")
	writeJSON(w, http.StatusOK, req)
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

// mailAccess is the mail agent's access to a connection: its grant, or
// none ("") when it has none or there is no mail agent.
func (s *server) mailAccess(r *http.Request, connID string) (string, string, error) {
	agentID, err := s.mailAgentID(r.Context())
	if err != nil || agentID == "" {
		return "", "", err
	}
	conns, err := s.Store.Connections(r.Context())
	if err != nil {
		return "", "", err
	}
	for _, c := range conns {
		if c.ID != connID {
			continue
		}
		for _, g := range c.Agents {
			if g.AgentID == agentID {
				return agentID, g.Access, nil
			}
		}
	}
	return agentID, "", nil
}

func (s *server) mailDiscussions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	_, m, ok := s.mailThread(w, r, q.Get("connection"), q.Get("message"))
	if !ok {
		return
	}
	agentID, access, err := s.mailAccess(r, m.ConnectionID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	out := mailDiscussions{ThreadID: m.ThreadID, MailAgentID: agentID, Agents: []mailAgent{}, Rooms: []store.Room{}}
	if access != "" {
		out.Agents = append(out.Agents, mailAgent{AgentID: agentID, Access: access})
	}
	rooms, err := s.Store.MailRooms(r.Context(), m.ConnectionID, m.ThreadID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	// Discussions with agents that were the mail agent before stay hidden.
	for _, room := range rooms {
		if agentID != "" && room.AgentID == agentID {
			out.Rooms = append(out.Rooms, room)
		}
	}
	writeJSON(w, http.StatusOK, out)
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
	agentID, access, err := s.mailAccess(r, conn.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	if agentID == "" {
		writeError(w, http.StatusConflict, "NO_MAIL_AGENT", "no mail agent is set; choose one in Apps → Email")
		return
	}
	if req.AgentID != "" && req.AgentID != agentID {
		writeError(w, http.StatusForbidden, "NOT_MAIL_AGENT", "only the mail agent discusses emails")
		return
	}
	if access == "" {
		writeError(w, http.StatusForbidden, "NOT_GRANTED",
			"the mail agent has no access to "+conn.Account+"; grant it in Apps → Email first")
		return
	}
	room, err := s.Store.MailRoom(r.Context(), agentID, conn.ID, m.ThreadID, m.ID, dispatch.MailBrief(conn.Account, m))
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, room)
}
