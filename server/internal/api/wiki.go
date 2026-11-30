package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/files"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// maxWikiPage keeps pages to readable text.
const maxWikiPage = 1 << 20

func (s *server) registerWikiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/wiki", s.owner(s.wikiPages))
	mux.HandleFunc("GET /api/wiki/page", s.owner(s.wikiPage))
	mux.HandleFunc("PUT /api/wiki/page", s.owner(s.wikiOwnerWrite))
	mux.HandleFunc("DELETE /api/wiki/page", s.owner(s.wikiOwnerDelete))
	mux.HandleFunc("GET /api/wiki/history", s.owner(s.wikiHistory))
	mux.HandleFunc("GET /api/wiki/revisions/{id}", s.owner(s.wikiRevision))
	mux.HandleFunc("POST /api/wiki/revisions/{id}/revert", s.owner(s.wikiRevert))
	mux.HandleFunc("GET /api/wiki/search", s.owner(s.wikiSearch))
	mux.HandleFunc("GET /api/wiki/status", s.owner(s.wikiStatus))
	mux.HandleFunc("PUT /api/wiki/librarian", s.owner(s.wikiSetLibrarian))
	mux.HandleFunc("POST /api/wiki/ingest", s.owner(s.wikiIngest))
	mux.HandleFunc("PATCH /api/messages/{id}", s.owner(s.updateMessage))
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
	s.wikiPages(w, r)
}

func (s *server) wikiPages(w http.ResponseWriter, r *http.Request) {
	pages, err := s.Store.WikiPages(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, pages)
}

func (s *server) currentPage(w http.ResponseWriter, r *http.Request) (store.WikiRevision, bool) {
	p, ok := wikiPath(w, r)
	if !ok {
		return store.WikiRevision{}, false
	}
	rev, err := s.Store.WikiPageRevision(r.Context(), p)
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
	rev, ok := s.currentPage(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	io.WriteString(w, rev.Body)
}

func (s *server) wikiPage(w http.ResponseWriter, r *http.Request) {
	if rev, ok := s.currentPage(w, r); ok {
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
	if changed && rev.Author == store.WikiOwner {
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
	s.savePage(w, r.Context(), store.WikiRevision{Path: p, Body: body, Author: store.WikiLibrarian, Sources: []store.WikiSource{src}, JobID: r.PathValue("job")})
}

func (s *server) wikiJobDelete(w http.ResponseWriter, r *http.Request, src store.WikiSource) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	s.savePage(w, r.Context(), store.WikiRevision{Path: p, Deleted: true, Author: store.WikiLibrarian, Sources: []store.WikiSource{src}, JobID: r.PathValue("job")})
}

func (s *server) wikiOwnerWrite(w http.ResponseWriter, r *http.Request) {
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
	s.savePage(w, r.Context(), store.WikiRevision{Path: p, Body: req.Body, Author: store.WikiOwner, Note: req.Note})
}

func (s *server) wikiOwnerDelete(w http.ResponseWriter, r *http.Request) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	s.savePage(w, r.Context(), store.WikiRevision{Path: p, Deleted: true, Author: store.WikiOwner})
}

func (s *server) wikiHistory(w http.ResponseWriter, r *http.Request) {
	p, ok := wikiPath(w, r)
	if !ok {
		return
	}
	revs, err := s.Store.WikiHistory(r.Context(), p)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, revs)
}

func (s *server) revisionByPath(w http.ResponseWriter, r *http.Request) (store.WikiRevision, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "REVISION_NOT_FOUND", "no such revision")
		return store.WikiRevision{}, false
	}
	rev, err := s.Store.GetWikiRevision(r.Context(), id)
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

func (s *server) wikiRevision(w http.ResponseWriter, r *http.Request) {
	if rev, ok := s.revisionByPath(w, r); ok {
		writeJSON(w, http.StatusOK, rev)
	}
}

// wikiRevert saves an old revision's text as a new owner revision.
func (s *server) wikiRevert(w http.ResponseWriter, r *http.Request) {
	rev, ok := s.revisionByPath(w, r)
	if !ok {
		return
	}
	s.savePage(w, r.Context(), store.WikiRevision{
		Path: rev.Path, Body: rev.Body, Deleted: rev.Deleted, Author: store.WikiOwner,
		Note: "Reverted to revision " + strconv.FormatInt(rev.ID, 10),
	})
}

func (s *server) wikiSearch(w http.ResponseWriter, r *http.Request) {
	hits, err := s.Store.SearchWiki(r.Context(), r.URL.Query().Get("q"))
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
	writeJSON(w, http.StatusOK, map[string]any{"librarian_agent_id": librarian, "running": s.Dispatcher.WikiRunning(), "jobs": jobs})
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
			computer, _ := s.Store.GetComputer(ctx, agent.ComputerID)
			out["librarian"] = map[string]any{
				"id": agent.ID, "name": agent.Name, "provider": agent.Provider,
				"profile": dispatch.LibrarianFor(agent, computer),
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
