package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/files"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// maxWikiPage keeps pages to readable text.
const maxWikiPage = 1 << 20

func (s *server) registerWikiRoutes(mux *http.ServeMux) {
	// The shared wiki and each agent's memory have the same page API.
	for prefix, scope := range map[string]func(scoped) http.HandlerFunc{
		"/api/wiki":                  s.wikiScope,
		"/api/agents/{agent}/memory": s.agentScope,
	} {
		mux.HandleFunc("GET "+prefix, scope(s.wikiPages))
		mux.HandleFunc("GET "+prefix+"/page", scope(s.wikiPage))
		mux.HandleFunc("PUT "+prefix+"/page", scope(s.wikiOwnerWrite))
		mux.HandleFunc("DELETE "+prefix+"/page", scope(s.wikiOwnerDelete))
		mux.HandleFunc("GET "+prefix+"/history", scope(s.wikiHistory))
		mux.HandleFunc("GET "+prefix+"/revisions/{id}", scope(s.wikiRevision))
		mux.HandleFunc("POST "+prefix+"/revisions/{id}/revert", scope(s.wikiRevert))
		mux.HandleFunc("GET "+prefix+"/search", scope(s.wikiSearch))
	}
	mux.HandleFunc("GET /api/wiki/status", s.owner(s.wikiStatus))
	mux.HandleFunc("PUT /api/wiki/librarian", s.owner(s.wikiSetLibrarian))
	mux.HandleFunc("POST /api/wiki/ingest", s.owner(s.wikiIngest))
	mux.HandleFunc("POST /api/wiki/tidy", s.owner(s.wikiTidy))
	mux.HandleFunc("PATCH /api/messages/{id}", s.owner(s.updateMessage))
	mux.HandleFunc("POST /api/messages/{id}/cards/{card}/answer", s.owner(s.answerCard))
	mux.HandleFunc("POST /api/messages/{id}/cards/{card}/decide", s.owner(s.decideCard))
	mux.HandleFunc("GET /api/rooms/{id}/memory", s.owner(s.roomMemory))
	mux.HandleFunc("POST /api/rooms/{id}/memory/ingest", s.owner(s.roomIngest))

	// botd: everyone reads (the agents' read-only copy); only the computer
	// running the current librarian job writes, through that job's path.
	mux.HandleFunc("GET /api/daemon/wiki/files", s.daemonWiki(s.wikiList))
	mux.HandleFunc("GET /api/daemon/wiki/files/content", s.daemonWiki(s.wikiRaw))
	mux.HandleFunc("GET /api/daemon/wiki/jobs/{job}/files", s.daemonWikiJob(s.wikiList))
	mux.HandleFunc("GET /api/daemon/wiki/jobs/{job}/files/content", s.daemonWikiJob(s.wikiRaw))
	mux.HandleFunc("PUT /api/daemon/wiki/jobs/{job}/files/content", s.daemonWikiJob(s.wikiJobWrite))
	mux.HandleFunc("DELETE /api/daemon/wiki/jobs/{job}/files/content", s.daemonWikiJob(s.wikiJobDelete))

	// botd: an agent's memory is read by its own computer, and written only
	// while that computer runs one of the agent's turns.
	mux.HandleFunc("GET /api/daemon/agents/{agent}/memory/files", s.daemonMemory(false, s.wikiPages))
	mux.HandleFunc("GET /api/daemon/agents/{agent}/memory/files/content", s.daemonMemory(false, s.memoryRaw))
	mux.HandleFunc("PUT /api/daemon/agents/{agent}/memory/files/content", s.daemonMemory(true, s.memoryWrite))
	mux.HandleFunc("DELETE /api/daemon/agents/{agent}/memory/files/content", s.daemonMemory(true, s.memoryDelete))
}

// scoped is a page handler for one scope: the wiki or an agent's memory.
type scoped func(w http.ResponseWriter, r *http.Request, scope string)

func (s *server) wikiScope(h scoped) http.HandlerFunc {
	return s.owner(func(w http.ResponseWriter, r *http.Request) { h(w, r, store.ScopeWiki) })
}

func (s *server) agentScope(h scoped) http.HandlerFunc {
	return s.owner(func(w http.ResponseWriter, r *http.Request) {
		agent, err := s.Store.GetAgent(r.Context(), r.PathValue("agent"))
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "AGENT_NOT_FOUND", "no such agent")
			return
		}
		if err != nil {
			writeInternal(w, s.Logger, err)
			return
		}
		h(w, r, store.AgentScope(agent.ID))
	})
}

// daemonMemory authenticates botd for an agent of its own computer; writes
// also need one of that agent's turns running there.
func (s *server) daemonMemory(write bool, h scoped) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		computer, ok := s.daemonComputer(w, r)
		if !ok {
			return
		}
		agent, err := s.Store.GetAgent(r.Context(), r.PathValue("agent"))
		if err != nil || agent.ComputerID != computer.ID {
			writeError(w, http.StatusForbidden, "NOT_YOUR_AGENT", "the agent does not run on this computer")
			return
		}
		if write && !s.Dispatcher.AgentRunning(computer.ID, agent.ID) {
			writeError(w, http.StatusForbidden, "TURN_NOT_RUNNING", "the agent has no turn running on this computer")
			return
		}
		h(w, r, store.AgentScope(agent.ID))
	}
}

func (s *server) memoryRaw(w http.ResponseWriter, r *http.Request, scope string) {
	rev, ok := s.currentPage(w, r, scope)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	io.WriteString(w, rev.Body)
}

func (s *server) memoryWrite(w http.ResponseWriter, r *http.Request, scope string) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	body, ok := readPage(w, r)
	if !ok {
		return
	}
	s.savePage(w, r.Context(), store.WikiRevision{Scope: scope, Path: p, Body: body, Author: store.WikiAgent})
}

func (s *server) memoryDelete(w http.ResponseWriter, r *http.Request, scope string) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	s.savePage(w, r.Context(), store.WikiRevision{Scope: scope, Path: p, Deleted: true, Author: store.WikiAgent})
}

type wikiHandler func(w http.ResponseWriter, r *http.Request, src store.WikiSource)

func (s *server) daemonWiki(h wikiHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.daemonComputer(w, r); ok {
			h(w, r, store.WikiSource{})
		}
	}
}

func (s *server) daemonWikiJob(h wikiHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		computer, ok := s.daemonComputer(w, r)
		if !ok {
			return
		}
		src, ok := s.Dispatcher.WikiSourceFor(computer.ID, r.PathValue("job"))
		if !ok {
			writeError(w, http.StatusForbidden, "JOB_NOT_RUNNING", "this computer is not running that wiki job")
			return
		}
		h(w, r, src)
	}
}

// wikiPath validates a page path like room file paths.
func wikiPath(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, err := files.CleanPath(r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_PATH", "invalid page path")
		return "", false
	}
	return p, true
}

// wikiList answers in the room-files shape botd's sync expects.
func (s *server) wikiList(w http.ResponseWriter, r *http.Request, _ store.WikiSource) {
	s.wikiPages(w, r, store.ScopeWiki)
}

func (s *server) wikiPages(w http.ResponseWriter, r *http.Request, scope string) {
	pages, err := s.Store.WikiPages(r.Context(), scope)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, pages)
}

func (s *server) currentPage(w http.ResponseWriter, r *http.Request, scope string) (store.WikiRevision, bool) {
	p, ok := wikiPath(w, r)
	if !ok {
		return store.WikiRevision{}, false
	}
	rev, err := s.Store.WikiPageRevision(r.Context(), scope, p)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "PAGE_NOT_FOUND", "no such page")
		return rev, false
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return rev, false
	}
	return rev, true
}

func (s *server) wikiRaw(w http.ResponseWriter, r *http.Request, _ store.WikiSource) {
	rev, ok := s.currentPage(w, r, store.ScopeWiki)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	io.WriteString(w, rev.Body)
}

func (s *server) wikiPage(w http.ResponseWriter, r *http.Request, scope string) {
	if rev, ok := s.currentPage(w, r, scope); ok {
		writeJSON(w, http.StatusOK, rev)
	}
}

func readPage(w http.ResponseWriter, r *http.Request) (string, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWikiPage+1))
	if err != nil || len(data) > maxWikiPage {
		writeError(w, http.StatusRequestEntityTooLarge, "PAGE_TOO_LARGE", "pages are limited to 1 MB")
		return "", false
	}
	if !utf8.Valid(data) {
		writeError(w, http.StatusBadRequest, "NOT_TEXT", "wiki pages must be UTF-8 text")
		return "", false
	}
	return string(data), true
}

func (s *server) savePage(w http.ResponseWriter, ctx context.Context, rev store.WikiRevision) {
	saved, changed, err := s.Store.SaveWikiPage(ctx, rev)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "PAGE_NOT_FOUND", "no such page")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	switch {
	case changed && rev.Scope != store.ScopeWiki:
		s.Hub.Publish(hub.Event{Type: dispatch.EventMemoryChanged, Data: map[string]string{"agent_id": strings.TrimPrefix(rev.Scope, "agent:"), "path": rev.Path}})
	case changed && rev.Author == store.WikiOwner:
		s.Hub.Publish(hub.Event{Type: dispatch.EventWikiChanged, Data: map[string]string{"path": rev.Path}})
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *server) wikiJobWrite(w http.ResponseWriter, r *http.Request, src store.WikiSource) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	body, ok := readPage(w, r)
	if !ok {
		return
	}
	var sources []store.WikiSource
	if src.RoomID != "" { // a tidy-up reads no conversation
		sources = []store.WikiSource{src}
	}
	s.savePage(w, r.Context(), store.WikiRevision{Path: p, Body: body, Author: store.WikiLibrarian, Sources: sources, JobID: r.PathValue("job")})
}

func (s *server) wikiJobDelete(w http.ResponseWriter, r *http.Request, src store.WikiSource) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	var sources []store.WikiSource
	if src.RoomID != "" {
		sources = []store.WikiSource{src}
	}
	s.savePage(w, r.Context(), store.WikiRevision{Path: p, Deleted: true, Author: store.WikiLibrarian, Sources: sources, JobID: r.PathValue("job")})
}

func (s *server) wikiOwnerWrite(w http.ResponseWriter, r *http.Request, scope string) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	var req struct {
		Body string `json:"body"`
		Note string `json:"note"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Body) > maxWikiPage {
		writeError(w, http.StatusRequestEntityTooLarge, "PAGE_TOO_LARGE", "pages are limited to 1 MB")
		return
	}
	s.savePage(w, r.Context(), store.WikiRevision{Scope: scope, Path: p, Body: req.Body, Author: store.WikiOwner, Note: req.Note})
}

func (s *server) wikiOwnerDelete(w http.ResponseWriter, r *http.Request, scope string) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	s.savePage(w, r.Context(), store.WikiRevision{Scope: scope, Path: p, Deleted: true, Author: store.WikiOwner})
}

func (s *server) wikiHistory(w http.ResponseWriter, r *http.Request, scope string) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	revs, err := s.Store.WikiHistory(r.Context(), scope, p)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, revs)
}

func (s *server) revisionByPath(w http.ResponseWriter, r *http.Request, scope string) (store.WikiRevision, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "REVISION_NOT_FOUND", "no such revision")
		return store.WikiRevision{}, false
	}
	rev, err := s.Store.GetWikiRevision(r.Context(), scope, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "REVISION_NOT_FOUND", "no such revision")
		return rev, false
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return rev, false
	}
	return rev, true
}

func (s *server) wikiRevision(w http.ResponseWriter, r *http.Request, scope string) {
	if rev, ok := s.revisionByPath(w, r, scope); ok {
		writeJSON(w, http.StatusOK, rev)
	}
}

// wikiRevert saves an old revision's text as a new owner revision.
func (s *server) wikiRevert(w http.ResponseWriter, r *http.Request, scope string) {
	rev, ok := s.revisionByPath(w, r, scope)
	if !ok {
		return
	}
	s.savePage(w, r.Context(), store.WikiRevision{
		Scope: scope, Path: rev.Path, Body: rev.Body, Deleted: rev.Deleted, Author: store.WikiOwner,
		Note: "Reverted to revision " + strconv.FormatInt(rev.ID, 10),
	})
}

func (s *server) wikiSearch(w http.ResponseWriter, r *http.Request, scope string) {
	hits, err := s.Store.SearchWiki(r.Context(), scope, r.URL.Query().Get("q"))
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, hits)
}

func (s *server) wikiStatus(w http.ResponseWriter, r *http.Request) {
	librarian, err := s.Store.GetMeta(r.Context(), dispatch.MetaLibrarian)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	jobs, err := s.Store.WikiJobs(r.Context(), 20)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	changed, err := s.Dispatcher.WikiTidyStatus(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	var last *store.WikiJob
	if j, err := s.Store.LastTidyJob(r.Context()); err == nil {
		last = &j
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"librarian_agent_id": librarian, "running": s.Dispatcher.WikiRunning(), "jobs": jobs,
		"tidy": map[string]any{"changed": changed, "threshold": dispatch.WikiTidyAfter, "last": last},
	})
}

// wikiTidy is "Tidy up now".
func (s *server) wikiTidy(w http.ResponseWriter, r *http.Request) {
	if reason := s.Dispatcher.WikiTidy(context.WithoutCancel(r.Context())); reason != "" {
		writeError(w, http.StatusConflict, "NOT_STARTED", reason)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *server) wikiSetLibrarian(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AgentID string `json:"agent_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.AgentID != "" {
		agent, err := s.Store.GetAgent(r.Context(), req.AgentID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "AGENT_NOT_FOUND", "no such agent")
			return
		}
		if !dispatch.LibrarianProvider(agent.Provider) {
			writeError(w, http.StatusBadRequest, "INVALID_PROVIDER", "the librarian runs unattended, which agy's terms forbid; choose an OpenCode agent")
			return
		}
		if agent.ID == s.mailMetaID(r.Context()) {
			writeError(w, http.StatusConflict, "MAIL_AGENT", agent.Name+" is the mail agent; create a separate agent for the librarian")
			return
		}
		// The librarian only does system work, so it must not be anyone's
		// room member.
		if n, err := s.Store.AgentRoomCount(r.Context(), agent.ID); err != nil {
			writeInternal(w, s.Logger, err)
			return
		} else if n > 0 {
			writeError(w, http.StatusConflict, "AGENT_IN_ROOMS", agent.Name+" is in "+strconv.Itoa(n)+" room(s); remove it from them, or create a separate agent for the librarian")
			return
		}
	}
	if err := s.Store.SetMeta(r.Context(), dispatch.MetaLibrarian, req.AgentID); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.Hub.Publish(hub.Event{Type: dispatch.EventWikiChanged, Data: map[string]string{}})
	w.WriteHeader(http.StatusNoContent)
}

// wikiIngest starts a job now instead of waiting for rooms to go quiet.
func (s *server) wikiIngest(w http.ResponseWriter, r *http.Request) {
	if reason := s.Dispatcher.WikiTick(context.WithoutCancel(r.Context()), true); reason != "" {
		writeError(w, http.StatusConflict, "NOT_STARTED", reason)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// updateMessage includes or excludes a message from memory.
func (s *server) updateMessage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Memory *bool `json:"memory"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Memory == nil {
		writeError(w, http.StatusBadRequest, "NOTHING_TO_CHANGE", "send memory")
		return
	}
	id := r.PathValue("id")
	if err := s.Store.SetMessageMemory(r.Context(), id, *req.Memory); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "MESSAGE_NOT_FOUND", "no such message")
		return
	} else if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	msg, err := s.Store.GetMessage(r.Context(), id)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.Hub.Publish(hub.Event{Type: dispatch.EventMessageUpdated, Data: msg})
	writeJSON(w, http.StatusOK, msg)
}

// roomMemory reports the librarian's work on one conversation: when it last
// organized it, what is waiting, and how the librarian runs.
func (s *server) roomMemory(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	out := map[string]any{"memory": room.Memory, "librarian": nil, "last_job": nil}
	if id, _ := s.Store.GetMeta(ctx, dispatch.MetaLibrarian); id != "" {
		if agent, err := s.Store.GetAgent(ctx, id); err == nil {
			out["librarian"] = map[string]any{
				"id": agent.ID, "name": agent.Name, "provider": agent.Provider,
				"profile": dispatch.LibrarianFor(agent),
				"online":  s.Dispatcher.Online(agent.ComputerID),
			}
		}
	}
	if job, err := s.Store.LastWikiJob(ctx, room.ID); err == nil {
		out["last_job"] = job
	}
	checkpoint, err := s.Store.WikiCheckpoint(ctx, room.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	pending, err := s.Store.CountMessagesAfter(ctx, room.ID, checkpoint, "")
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	running := s.Dispatcher.WikiRunningRoom()
	out["pending"] = pending
	out["running"] = running == room.ID
	out["busy"] = running != "" && running != room.ID
	writeJSON(w, http.StatusOK, out)
}

// roomIngest has the librarian organize this conversation now.
func (s *server) roomIngest(w http.ResponseWriter, r *http.Request) {
	room, ok := s.room(w, r)
	if !ok {
		return
	}
	if reason := s.Dispatcher.WikiIngestRoom(r.Context(), room.ID); reason != "" {
		writeError(w, http.StatusConflict, "NOT_STARTED", reason)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
}

// answerCard saves the owner's answers to a question card and posts them as
// the owner's message, which wakes the agent that asked.
func (s *server) answerCard(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Answers []store.CardAnswer `json:"answers"`
	}
	if !decode(w, r, &req) {
		return
	}
	ctx := r.Context()
	msg, err := s.Store.GetMessage(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "MESSAGE_NOT_FOUND", "no such message")
		return
	} else if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	room, err := s.Store.GetRoom(ctx, msg.RoomID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	if room.Archived {
		writeError(w, http.StatusConflict, "ROOM_ARCHIVED", "the room is archived")
		return
	}
	m, err := s.Dispatcher.AnswerCard(ctx, msg.ID, r.PathValue("card"), req.Answers)
	switch {
	case errors.Is(err, dispatch.ErrNotChoiceCard), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "CARD_NOT_FOUND", "no such question card")
	case errors.Is(err, store.ErrCardAnswered):
		writeError(w, http.StatusConflict, "CARD_ANSWERED", "the card was answered already")
	case errors.Is(err, dispatch.ErrBadAnswers):
		writeError(w, http.StatusBadRequest, "INVALID_ANSWERS", err.Error())
	case err != nil:
		writeInternal(w, s.Logger, err)
	default:
		writeJSON(w, http.StatusCreated, m)
	}
}

// decideCard approves or rejects an approval card. An approval runs the held
// write; either way the decision is posted as the owner's message, which
// wakes the agent.
func (s *server) decideCard(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Approve *bool                      `json:"approve"`
		Note    string                     `json:"note"`
		Args    map[string]json.RawMessage `json:"args"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Approve == nil {
		writeError(w, http.StatusBadRequest, "INVALID_DECISION", "send approve: true or false")
		return
	}
	ctx := r.Context()
	msg, err := s.Store.GetMessage(ctx, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "MESSAGE_NOT_FOUND", "no such message")
		return
	} else if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	room, err := s.Store.GetRoom(ctx, msg.RoomID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	if room.Archived {
		writeError(w, http.StatusConflict, "ROOM_ARCHIVED", "the room is archived")
		return
	}
	m, err := s.Dispatcher.DecideCard(ctx, msg.ID, r.PathValue("card"), *req.Approve, req.Note, req.Args)
	switch {
	case errors.Is(err, dispatch.ErrBadEdit):
		writeError(w, http.StatusBadRequest, "INVALID_EDIT", err.Error())
	case errors.Is(err, dispatch.ErrNotApprovalCard), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "CARD_NOT_FOUND", "no such approval card")
	case errors.Is(err, store.ErrCardDecided):
		writeError(w, http.StatusConflict, "CARD_DECIDED", "the card was decided already")
	case err != nil:
		writeInternal(w, s.Logger, err)
	default:
		writeJSON(w, http.StatusCreated, m)
	}
}
