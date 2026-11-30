package api

import (
	"net/http"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
)

func (s *server) registerSettingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings/context", s.owner(s.getContext))
	mux.HandleFunc("PUT /api/settings/context", s.owner(s.putContext))
	mux.HandleFunc("GET /api/rooms/{id}/context", s.owner(s.roomContext))
	mux.HandleFunc("POST /api/rooms/{id}/agents/{agent}/new-session", s.owner(s.newSession))
}

// roomContext reports what each member agent carries in the conversation,
// with the limits that apply.
func (s *server) roomContext(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	agents, err := s.Dispatcher.ConversationContext(r.Context(), room.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": dispatch.LoadContext(r.Context(), s.Store), "agents": agents})
}

// newSession makes the agent's next reply here start a fresh session.
func (s *server) newSession(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	agents, err := s.Store.RoomAgents(r.Context(), room.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	id := r.PathValue("agent")
	member := false
	for _, a := range agents {
		member = member || a.ID == id
	}
	if !member {
		writeError(w, http.StatusNotFound, "AGENT_NOT_IN_ROOM", "the agent is not in this conversation")
		return
	}
	if err := s.Dispatcher.ResetSession(r.Context(), id, room.ID); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// getContext returns how much context agent sessions carry, with the
// defaults so the web app can offer to restore them.
func (s *server) getContext(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": dispatch.LoadContext(r.Context(), s.Store),
		"defaults": dispatch.DefaultContext,
	})
}

func (s *server) putContext(w http.ResponseWriter, r *http.Request) {
	var c dispatch.ContextConfig
	if !decode(w, r, &c) {
		return
	}
	if err := c.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_SETTING", err.Error())
		return
	}
	if err := dispatch.SaveContext(r.Context(), s.Store, c); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}
