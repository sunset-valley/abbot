package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func (s *server) registerBrowserRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/computers/{id}/browser", s.owner(s.openBrowser))
	mux.HandleFunc("GET /api/agents/{id}/browser/screenshot", s.owner(s.agentScreenshot))
	mux.HandleFunc("GET /api/rooms/{id}/browsers", s.owner(s.roomBrowsers))
}

// roomBrowsers reports, per member agent, whether its computer's agent
// Chrome has a web page open, so the web app shows the live view only then. An agent whose computer is
// offline, or does not answer, counts as having none.
func (s *server) roomBrowsers(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	agents, err := s.Store.RoomAgents(r.Context(), room.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	open := map[string]bool{}
	for _, a := range agents {
		if !s.Dispatcher.Online(a.ComputerID) {
			open[a.ID] = false
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		res, err := s.Dispatcher.Browser(ctx, a.ComputerID, protocol.BrowserStatus, a.ID)
		cancel()
		open[a.ID] = err == nil && res.Error == "" && !res.NoWindow
	}
	writeJSON(w, http.StatusOK, open)
}

// openBrowser shows a window of the computer's agent browser, where the owner
// signs in to sites the agents then share.
func (s *server) openBrowser(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetComputer(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "COMPUTER_NOT_FOUND", "computer not found")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	res, ok := s.browser(w, r, c.ID, protocol.BrowserOpen, "")
	if !ok {
		return
	}
	if res.Error != "" {
		writeError(w, http.StatusBadGateway, "BROWSER_FAILED", res.Error)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// agentScreenshot returns a JPEG of the most recently used web page in the
// agent's computer's agent Chrome. Agents of one computer share that Chrome,
// so this is not necessarily the agent's own page.
func (s *server) agentScreenshot(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.GetAgent(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "AGENT_NOT_FOUND", "agent not found")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	res, ok := s.browser(w, r, a.ComputerID, protocol.BrowserScreenshot, a.ID)
	if !ok {
		return
	}
	switch {
	case res.NoWindow:
		writeError(w, http.StatusNotFound, "NO_WINDOW", "no web page is open in the agent browser")
	case res.Error != "":
		writeError(w, http.StatusBadGateway, "BROWSER_FAILED", res.Error)
	default:
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(res.Image)
	}
}

func (s *server) browser(w http.ResponseWriter, r *http.Request, computerID, action, agentID string) (protocol.BrowserDone, bool) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	res, err := s.Dispatcher.Browser(ctx, computerID, action, agentID)
	switch {
	case errors.Is(err, dispatch.ErrOffline):
		writeError(w, http.StatusConflict, "COMPUTER_OFFLINE", "the computer is offline")
		return res, false
	case err != nil:
		writeError(w, http.StatusGatewayTimeout, "BROWSER_TIMEOUT", "the computer did not answer in time")
		return res, false
	}
	return res, true
}
