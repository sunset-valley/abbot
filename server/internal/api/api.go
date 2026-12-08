// Package api builds the server's HTTP handler: the owner's JSON API under
// /api, the daemon endpoints under /api/daemon, the health check, and the
// built web app.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/files"
	"github.com/sunset-valley/abbot/server/internal/gcal"
	"github.com/sunset-valley/abbot/server/internal/gmail"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
	"github.com/sunset-valley/abbot/server/internal/version"
)

const (
	sessionCookie = "bot_session"
	sessionTTL    = 30 * 24 * time.Hour
	pairingTTL    = 10 * time.Minute
)

// Options configures the handler.
type Options struct {
	Store         *store.Store
	Hub           *hub.Hub
	Dispatcher    *dispatch.Dispatcher
	Files         *files.Store
	OwnerPassword string
	WebDir        string
	Logger        *slog.Logger
	// Slack is the bridge, or nil when Slack is not configured.
	Slack interface{ Connected() bool }
	// Gmail is Google's client for Gmail connections, and the OAuth client
	// for every Google connection, or nil when no Google OAuth client is
	// configured.
	Gmail *gmail.Client
	// Calendar is the Google Calendar API, set along with Gmail.
	Calendar *gcal.Client
	// PublicURL is the web app's address, which OAuth redirects return to.
	PublicURL string
}

type server struct {
	Options
	limiter *loginLimiter
	states  oauthStates
}

// New returns the root handler.
func New(opts Options) http.Handler {
	s := &server{Options: opts, limiter: newLoginLimiter()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)

	mux.HandleFunc("POST /api/session", s.login)
	mux.HandleFunc("GET /api/session", s.owner(s.session))
	mux.HandleFunc("DELETE /api/session", s.logout)

	mux.HandleFunc("GET /api/events", s.owner(s.events))

	mux.HandleFunc("GET /api/rooms", s.owner(s.listRooms))
	mux.HandleFunc("POST /api/rooms", s.owner(s.createRoom))
	mux.HandleFunc("PATCH /api/rooms/{id}", s.owner(s.updateRoom))
	mux.HandleFunc("DELETE /api/rooms/{id}", s.owner(s.deleteRoom))
	mux.HandleFunc("GET /api/rooms/{id}/messages", s.owner(s.listMessages))
	mux.HandleFunc("POST /api/rooms/{id}/messages", s.owner(s.postMessage))
	mux.HandleFunc("GET /api/rooms/{id}/agents", s.owner(s.roomAgents))
	mux.HandleFunc("PUT /api/rooms/{id}/agents/{agent}", s.owner(s.addRoomAgent))
	mux.HandleFunc("DELETE /api/rooms/{id}/agents/{agent}", s.owner(s.removeRoomAgent))

	mux.HandleFunc("GET /api/computers", s.owner(s.listComputers))
	mux.HandleFunc("POST /api/computers/pairing-codes", s.owner(s.createPairingCode))
	mux.HandleFunc("PATCH /api/computers/{id}", s.owner(s.renameComputer))
	mux.HandleFunc("DELETE /api/computers/{id}", s.owner(s.deleteComputer))

	mux.HandleFunc("GET /api/agents", s.owner(s.listAgents))
	mux.HandleFunc("POST /api/agents", s.owner(s.createAgent))
	mux.HandleFunc("PATCH /api/agents/{id}", s.owner(s.updateAgent))
	mux.HandleFunc("DELETE /api/agents/{id}", s.owner(s.deleteAgent))
	mux.HandleFunc("GET /api/agents/{id}/dm", s.owner(s.agentDM))

	mux.HandleFunc("POST /api/turns/{id}/cancel", s.owner(s.cancelTurn))
	mux.HandleFunc("POST /api/messages/{id}/retry", s.owner(s.retryMessage))

	s.registerFileRoutes(mux)
	s.registerNoteRoutes(mux)
	s.registerTaskRoutes(mux)
	s.registerTodoRoutes(mux)
	s.registerRoutineRoutes(mux)
	s.registerBrowserRoutes(mux)
	s.registerWikiRoutes(mux)
	s.registerActivityRoutes(mux)
	s.registerSettingsRoutes(mux)
	s.registerConnectionRoutes(mux)
	s.registerMailRoutes(mux)
	s.registerAppRoutes(mux)
	mux.HandleFunc("GET /api/slack", s.owner(s.slackStatus))
	mux.HandleFunc("DELETE /api/slack/links/{channel}", s.owner(s.slackUnlink))

	mux.HandleFunc("POST /api/daemon/pair", s.pair)
	mux.HandleFunc("GET /api/daemon/connect", s.daemonConnect)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such endpoint")
	})
	if opts.WebDir != "" {
		mux.Handle("/", spa(opts.WebDir))
	}
	return logRequests(opts.Logger, mux)
}

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	status, code := "ok", http.StatusOK
	if err := s.Store.Ping(ctx); err != nil {
		status, code = "database_unavailable", http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]string{"status": status, "version": version.Version})
}

// ---- Owner auth ----

func (s *server) owner(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err == nil {
			ok, err := s.Store.ValidSession(r.Context(), c.Value)
			if err != nil {
				writeInternal(w, s.Logger, err)
				return
			}
			if ok {
				next(w, r)
				return
			}
		}
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "sign in first")
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	ip := clientIP(r)
	if !s.limiter.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "too many wrong passwords; try again in a few minutes")
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.Password), []byte(s.OwnerPassword)) != 1 {
		s.limiter.fail(ip)
		s.Logger.Warn("login.failed", "ip", ip)
		time.Sleep(500 * time.Millisecond)
		writeError(w, http.StatusUnauthorized, "WRONG_PASSWORD", "wrong password")
		return
	}
	token := newToken()
	if err := s.Store.CreateSession(r.Context(), token, sessionTTL); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
	writeJSON(w, http.StatusOK, map[string]bool{"signed_in": true})
}

func (s *server) session(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"signed_in": true})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.Store.DeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	w.WriteHeader(http.StatusNoContent)
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

// ---- Events ----

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "streaming unsupported")
		return
	}
	frames, unsubscribe := s.Hub.Subscribe()
	defer unsubscribe()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	io.WriteString(w, "event: ready\ndata: {}\n\n")
	flusher.Flush()
	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			io.WriteString(w, ": keepalive\n\n")
			flusher.Flush()
		case f, ok := <-frames:
			if !ok {
				return // fell behind; the client reconnects and refetches
			}
			io.WriteString(w, "event: "+f.Type+"\ndata: ")
			w.Write(f.JSON)
			io.WriteString(w, "\n\n")
			flusher.Flush()
		}
	}
}

// ---- Rooms and messages ----

func (s *server) listRooms(w http.ResponseWriter, r *http.Request) {
	rooms, err := s.Store.ListRooms(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, rooms)
}

func (s *server) createRoom(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 80 {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", "room name must be 1 to 80 characters")
		return
	}
	room, err := s.Store.CreateRoom(r.Context(), name)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, room)
}

func (s *server) updateRoom(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	var req struct {
		Name     *string `json:"name"`
		Archived *bool   `json:"archived"`
		Brief    *string `json:"brief"`
	}
	if !decode(w, r, &req) {
		return
	}
	if room.IsDM() && (req.Name != nil || req.Archived != nil || req.Brief != nil) {
		writeError(w, http.StatusConflict, "DM_FIXED", "a direct message cannot be renamed, archived or given a brief")
		return
	}
	notice := ""
	if req.Brief != nil {
		brief := strings.TrimSpace(*req.Brief)
		if len([]rune(brief)) > maxBrief {
			writeError(w, http.StatusBadRequest, "INVALID_BRIEF", "the brief is limited to 4000 characters")
			return
		}
		notice = briefNotice(room.Brief, brief)
		room.Brief = brief
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || len(name) > 80 {
			writeError(w, http.StatusBadRequest, "INVALID_NAME", "room name must be 1 to 80 characters")
			return
		}
		room.Name = name
	}
	if req.Archived != nil {
		room.Archived = *req.Archived
	}
	if err := s.Store.UpdateRoom(r.Context(), room); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	if room.Archived {
		s.Dispatcher.PauseRoutines(r.Context(), room.ID, "")
	}
	if notice != "" {
		m, err := s.Store.InsertMessage(r.Context(), store.Message{
			RoomID: room.ID, AuthorKind: "system", AuthorName: "system", Body: notice, Status: store.StatusComplete,
		})
		if err == nil {
			s.publishMessage(m)
		}
	}
	writeJSON(w, http.StatusOK, room)
}

// deleteRoom removes a room for good: its conversation, notes, tasks,
// routines and files, here and in each botd's local copy. Wiki pages the
// librarian already filed from it stay.
func (s *server) deleteRoom(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	if room.IsDM() && !room.IsMail() {
		writeError(w, http.StatusConflict, "DM_FIXED", "a direct message goes away with its agent")
		return
	}
	// The row goes first, so late writes from a stopping turn are refused
	// instead of recreating the room's folder.
	if err := s.Store.DeleteRoom(r.Context(), room.ID); err != nil {
		s.writeStoreResult(w, err, "ROOM_NOT_FOUND")
		return
	}
	s.Dispatcher.RoomDeleted(room.ID)
	if err := s.Files.RemoveRoom(room.ID); err != nil {
		s.Logger.Warn("room.files_remove_failed", "room_id", room.ID, "error", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) room(w http.ResponseWriter, r *http.Request) (store.Room, bool) {
	room, err := s.Store.GetRoom(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ROOM_NOT_FOUND", "no such room")
		return room, false
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return room, false
	}
	return room, true
}

func (s *server) listMessages(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	var before int64
	if v := r.URL.Query().Get("before_seq"); v != "" {
		if _, err := fmtSscan(v, &before); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_CURSOR", "before_seq must be a number")
			return
		}
	}
	msgs, err := s.Store.ListMessages(r.Context(), room.ID, before, 100)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, msgs)
}

func (s *server) postMessage(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	var req struct {
		Body string `json:"body"`
		// Interrupt stops the replies in progress of the agents the
		// message wakes, instead of queueing it after them.
		Interrupt bool `json:"interrupt"`
		// Files are room files sent with the message, uploaded first.
		Files []string `json:"files"`
	}
	if !decode(w, r, &req) {
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" && len(req.Files) == 0 || len(body) > 100_000 {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "message must be 1 to 100000 characters")
		return
	}
	if len(req.Files) > 20 {
		writeError(w, http.StatusBadRequest, "INVALID_FILES", "attach at most 20 files")
		return
	}
	var attached []string
	for _, p := range req.Files {
		fh, f, err := s.Files.Open(room.ID, p)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_FILES", "no room file "+p)
			return
		}
		fh.Close()
		attached = append(attached, f.Path)
	}
	if room.Archived {
		writeError(w, http.StatusConflict, "ROOM_ARCHIVED", "the room is archived")
		return
	}
	// A system agent takes no direct messages; the mail agent's mail
	// discussions are what it is for.
	if room.IsDM() && !room.IsMail() && s.refuseSystemAgent(w, r.Context(), room.AgentID) {
		return
	}
	m, err := s.Dispatcher.PostOwnerFrom(r.Context(), store.Message{RoomID: room.ID, Body: body, Files: attached}, req.Interrupt)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (s *server) roomAgents(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	agents, err := s.Store.RoomAgents(r.Context(), room.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, agents)
}

func (s *server) addRoomAgent(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	if room.IsDM() {
		writeError(w, http.StatusConflict, "DM_MEMBERS_FIXED", "a direct message has exactly its own agent; start a room to bring in others")
		return
	}
	agent, err := s.Store.GetAgent(r.Context(), r.PathValue("agent"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "AGENT_NOT_FOUND", "no such agent")
		return
	}
	if err == nil && s.refuseSystemAgent(w, r.Context(), agent.ID) {
		return
	}
	if err != nil || s.Store.AddRoomAgent(r.Context(), room.ID, agent.ID) != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) removeRoomAgent(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	if room.IsDM() {
		writeError(w, http.StatusConflict, "DM_MEMBERS_FIXED", "a direct message has exactly its own agent; start a room to bring in others")
		return
	}
	if err := s.Store.RemoveRoomAgent(r.Context(), room.ID, r.PathValue("agent")); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.Dispatcher.PauseRoutines(r.Context(), room.ID, r.PathValue("agent"))
	w.WriteHeader(http.StatusNoContent)
}

// ---- Computers ----

type computerView struct {
	store.Computer
	Online bool `json:"online"`
}

func (s *server) listComputers(w http.ResponseWriter, r *http.Request) {
	cs, err := s.Store.ListComputers(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	out := make([]computerView, len(cs))
	for i, c := range cs {
		out[i] = computerView{Computer: c, Online: s.Dispatcher.Online(c.ID)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createPairingCode(w http.ResponseWriter, r *http.Request) {
	code, expires, err := s.Store.CreatePairingCode(r.Context(), pairingTTL)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"code": code, "expires_at": expires})
}

func (s *server) renameComputer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 80 {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", "computer name must be 1 to 80 characters")
		return
	}
	s.writeStoreResult(w, s.Store.RenameComputer(r.Context(), r.PathValue("id"), name), "COMPUTER_NOT_FOUND")
}

func (s *server) deleteComputer(w http.ResponseWriter, r *http.Request) {
	s.writeStoreResult(w, s.Store.DeleteComputer(r.Context(), r.PathValue("id")), "COMPUTER_NOT_FOUND")
}

// ---- Agents ----

type agentRequest struct {
	ComputerID   *string `json:"computer_id"`
	Name         *string `json:"name"`
	Avatar       *string `json:"avatar"`
	Color        *string `json:"color"`
	SystemPrompt *string `json:"system_prompt"`
	Provider     *string `json:"provider"`
	Model        *string `json:"model"`
	Effort       *string `json:"effort"`
}

// knownEfforts are the reasoning efforts an agent may set; empty leaves the
// provider's default.
var knownEfforts = map[string]bool{"": true, "low": true, "medium": true, "high": true, "max": true}

// knownProviders are the provider names agents may use.
var knownProviders = map[string]bool{"opencode": true, "agy": true}

// validAgentName accepts 1 to 32 letters, digits, spaces, - or _, starting
// and ending with a letter or digit. Callers collapse runs of spaces first.
func validAgentName(name string) bool {
	if name == "" || len(name) > 32 {
		return false
	}
	for i, c := range name {
		alnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		edge := i == 0 || i == len(name)-1
		if !alnum && (edge || (c != '-' && c != '_' && c != ' ')) {
			return false
		}
	}
	return true
}

// validColor accepts an empty color or one in #rrggbb form.
func validColor(c string) bool {
	if c == "" {
		return true
	}
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	for _, r := range c[1:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func (req agentRequest) apply(a *store.Agent) (string, string) {
	if req.Name != nil {
		a.Name = strings.Join(strings.Fields(*req.Name), " ")
	}
	if req.Avatar != nil {
		a.Avatar = strings.TrimSpace(*req.Avatar)
	}
	if req.Color != nil {
		a.Color = strings.ToLower(strings.TrimSpace(*req.Color))
	}
	if req.SystemPrompt != nil {
		a.SystemPrompt = *req.SystemPrompt
	}
	if req.Provider != nil {
		a.Provider = *req.Provider
	}
	if req.Model != nil {
		a.Model = strings.TrimSpace(*req.Model)
	}
	if req.Effort != nil {
		a.Effort = strings.ToLower(strings.TrimSpace(*req.Effort))
	}
	if !validAgentName(a.Name) {
		return "INVALID_NAME", "agent names are 1 to 32 letters, digits, spaces, - or _, starting and ending with a letter or digit"
	}
	if !validColor(a.Color) {
		return "INVALID_COLOR", "color must be empty or #rrggbb"
	}
	if !knownProviders[a.Provider] {
		return "INVALID_PROVIDER", "provider must be opencode or agy"
	}
	if !knownEfforts[a.Effort] {
		return "INVALID_EFFORT", "effort must be empty, low, medium, high or max"
	}
	return "", ""
}

// agentView marks the agents doing system work (the librarian and the mail
// agent): they take no direct messages and join no rooms.
type agentView struct {
	store.Agent
	System bool `json:"system"`
	// DefaultEffort is the effort the agent runs with when Effort is empty:
	// its role's default.
	DefaultEffort string `json:"default_effort"`
}

func (s *server) listAgents(w http.ResponseWriter, r *http.Request) {
	agents, err := s.Store.ListAgents(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	lib, mail := s.librarianID(r.Context()), s.mailMetaID(r.Context())
	out := make([]agentView, len(agents))
	for i, a := range agents {
		isLib, isMail := a.ID != "" && a.ID == lib, a.ID != "" && a.ID == mail
		out[i] = agentView{Agent: a, System: isLib || isMail, DefaultEffort: dispatch.DefaultEffort(isLib, isMail)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) librarianID(ctx context.Context) string {
	id, _ := s.Store.GetMeta(ctx, dispatch.MetaLibrarian)
	return id
}

// mailMetaID is the mail agent as stored, without checking it still exists.
func (s *server) mailMetaID(ctx context.Context) string {
	id, _ := s.Store.GetMeta(ctx, dispatch.MetaMailAgent)
	return id
}

// refuseSystemAgent answers 409 when the agent is the librarian or the mail
// agent, which only do system work.
func (s *server) refuseSystemAgent(w http.ResponseWriter, ctx context.Context, agentID string) bool {
	switch {
	case agentID == "":
		return false
	case agentID == s.librarianID(ctx):
		writeError(w, http.StatusConflict, "SYSTEM_AGENT", "this agent is the librarian: it does system work and cannot chat or join rooms; pick another librarian in Settings first")
	case agentID == s.mailMetaID(ctx):
		writeError(w, http.StatusConflict, "SYSTEM_AGENT", "this agent is the mail agent: it only discusses emails in the mail app and cannot chat or join rooms; pick another mail agent in Apps → Email first")
	default:
		return false
	}
	return true
}

func (s *server) createAgent(w http.ResponseWriter, r *http.Request) {
	var req agentRequest
	if !decode(w, r, &req) {
		return
	}
	if req.ComputerID == nil {
		writeError(w, http.StatusBadRequest, "INVALID_COMPUTER", "computer_id is required")
		return
	}
	if _, err := s.Store.GetComputer(r.Context(), *req.ComputerID); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_COMPUTER", "no such computer")
		return
	}
	a := store.Agent{ComputerID: *req.ComputerID}
	if code, msg := req.apply(&a); code != "" {
		writeError(w, http.StatusBadRequest, code, msg)
		return
	}
	a, err := s.Store.CreateAgent(r.Context(), a)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "NAME_TAKEN", "another agent has this name")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (s *server) updateAgent(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.GetAgent(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "AGENT_NOT_FOUND", "no such agent")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	var req agentRequest
	if !decode(w, r, &req) {
		return
	}
	// An agent belongs to its computer for life; computer_id is ignored here.
	if code, msg := req.apply(&a); code != "" {
		writeError(w, http.StatusBadRequest, code, msg)
		return
	}
	err = s.Store.UpdateAgent(r.Context(), a)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "NAME_TAKEN", "another agent has this name")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// deleteAgent removes the agent, its DM (by cascade) and the DM's files,
// here and in each botd's local copy.
func (s *server) deleteAgent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	dm, dmErr := s.Store.FindDM(r.Context(), id)
	gone, _ := s.Store.MailRoomIDs(r.Context(), id, "")
	if err := s.Store.DeleteAgent(r.Context(), id); err != nil {
		s.writeStoreResult(w, err, "AGENT_NOT_FOUND")
		return
	}
	if dmErr == nil {
		gone = append(gone, dm.ID)
	}
	// Stop the DM's and mail discussions' replies and drop each botd's
	// local copy of them.
	s.cascadedRooms(gone)
	w.WriteHeader(http.StatusNoContent)
}

// cascadedRooms finishes deleting rooms whose rows went by cascade: their
// replies stop, and their files go here and in each botd.
func (s *server) cascadedRooms(ids []string) {
	for _, id := range ids {
		s.Dispatcher.RoomDeleted(id)
		if err := s.Files.RemoveRoom(id); err != nil {
			s.Logger.Warn("room.files_remove_failed", "room_id", id, "error", err)
		}
	}
}

// agentDM returns the agent's DM, opening it the first time.
func (s *server) agentDM(w http.ResponseWriter, r *http.Request) {
	if s.refuseSystemAgent(w, r.Context(), r.PathValue("id")) {
		return
	}
	room, err := s.Store.DM(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "AGENT_NOT_FOUND", "no such agent")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, room)
}

func (s *server) cancelTurn(w http.ResponseWriter, r *http.Request) {
	if !s.Dispatcher.Cancel(r.PathValue("id")) {
		writeError(w, http.StatusNotFound, "TURN_NOT_RUNNING", "the turn is not running")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// retryMessage runs a failed reply's turn again.
func (s *server) retryMessage(w http.ResponseWriter, r *http.Request) {
	switch err := s.Dispatcher.Retry(r.Context(), r.PathValue("id")); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "MESSAGE_NOT_FOUND", "no such message")
	case errors.Is(err, dispatch.ErrNotRetryable):
		writeError(w, http.StatusConflict, "NOT_RETRYABLE", "only a failed reply can be tried again")
	case errors.Is(err, dispatch.ErrAgentBusy):
		writeError(w, http.StatusConflict, "AGENT_BUSY", "the agent is already replying here")
	case err != nil:
		writeInternal(w, s.Logger, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

// ---- Helpers ----

func (s *server) writeStoreResult(w http.ResponseWriter, err error, notFoundCode string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, notFoundCode, "not found")
	case err != nil:
		writeInternal(w, s.Logger, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "request body must be valid JSON")
		return false
	}
	return true
}

// spa serves files from dir and falls back to index.html for any path that is
// not a file, so client-side routes survive a reload.
func spa(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := filepath.Clean("/" + r.URL.Path)
		if info, err := os.Stat(filepath.Join(dir, clean)); err == nil && !info.IsDir() {
			if strings.HasPrefix(clean, "/assets/") {
				// Vite fingerprints asset names, so they never change in place.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

// writeError writes the single error envelope every API error uses.
func writeError(w http.ResponseWriter, code int, errCode, message string) {
	writeJSON(w, code, map[string]any{"error": map[string]string{"code": errCode, "message": message}})
}

func writeInternal(w http.ResponseWriter, logger *slog.Logger, err error) {
	logger.Error("http.internal_error", "error", err)
	writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Flush and Unwrap let SSE and WebSocket upgrades reach the real writer.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if r.URL.Path == "/api/events" || r.URL.Path == "/api/daemon/connect" {
			return // long-lived; their duration is noise
		}
		logger.Info("http.request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "duration_ms", time.Since(start).Milliseconds())
	})
}
