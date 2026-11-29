package api

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/sunset-valley/abbot/server/internal/files"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// Room files are served for preview from the app's own origin, and agents
// write them, so they must never run as part of the app: a sandbox CSP turns
// any HTML or SVG into an inert, origin-less document.
const fileCSP = "sandbox; default-src 'none'; img-src data: 'self'; style-src 'unsafe-inline'; media-src 'self'"

func (s *server) registerFileRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/rooms/{id}/files", s.owner(s.ownerRoom(s.listFiles)))
	mux.HandleFunc("GET /api/rooms/{id}/files/content", s.owner(s.ownerRoom(s.readFile)))
	mux.HandleFunc("PUT /api/rooms/{id}/files/content", s.owner(s.ownerRoom(s.writeFile)))
	mux.HandleFunc("DELETE /api/rooms/{id}/files/content", s.owner(s.ownerRoom(s.deleteFile)))

	mux.HandleFunc("GET /api/daemon/rooms/{id}/files", s.daemonRoom(s.listFiles))
	mux.HandleFunc("GET /api/daemon/rooms/{id}/files/content", s.daemonRoom(s.readFile))
	mux.HandleFunc("PUT /api/daemon/rooms/{id}/files/content", s.daemonRoom(s.writeFile))
	mux.HandleFunc("DELETE /api/daemon/rooms/{id}/files/content", s.daemonRoom(s.deleteFile))
}

type roomHandler func(w http.ResponseWriter, r *http.Request, roomID string, notify bool)

// ownerRoom resolves the room for an owner request. Owner changes are
// announced right away; a daemon's changes are announced with its turn.
func (s *server) ownerRoom(h roomHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		room, ok := s.room(w, r)
		if ok {
			h(w, r, room.ID, true)
		}
	}
}

// daemonRoom authenticates a botd and checks that one of its computer's agents
// is in the room.
func (s *server) daemonRoom(h roomHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		computer, ok := s.daemonComputer(w, r)
		if !ok {
			return
		}
		roomID := r.PathValue("id")
		in, err := s.Store.ComputerInRoom(r.Context(), computer.ID, roomID)
		if err != nil {
			writeInternal(w, s.Logger, err)
			return
		}
		if !in {
			writeError(w, http.StatusForbidden, "not_in_room", "no agent of this computer is in the room")
			return
		}
		h(w, r, roomID, false)
	}
}

func (s *server) daemonComputer(w http.ResponseWriter, r *http.Request) (store.Computer, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing computer token")
		return store.Computer{}, false
	}
	c, err := s.Store.ComputerByToken(r.Context(), token)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "unknown_computer", "the computer token is not valid; pair again")
		return c, false
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return c, false
	}
	return c, true
}

func (s *server) fileError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, files.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, "INVALID_PATH", "file paths are relative, without .. or hidden parts")
	case errors.Is(err, files.ErrNotFound):
		writeError(w, http.StatusNotFound, "FILE_NOT_FOUND", "no such file")
	default:
		writeInternal(w, s.Logger, err)
	}
}

func (s *server) listFiles(w http.ResponseWriter, r *http.Request, roomID string, _ bool) {
	list, err := s.Files.List(roomID)
	if err != nil {
		s.fileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *server) readFile(w http.ResponseWriter, r *http.Request, roomID string, _ bool) {
	fh, f, err := s.Files.Open(roomID, r.URL.Query().Get("path"))
	if err != nil {
		s.fileError(w, err)
		return
	}
	defer fh.Close()
	ctype := mime.TypeByExtension(path.Ext(f.Path))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	if strings.HasPrefix(ctype, "text/") && !strings.Contains(ctype, "charset") {
		ctype += "; charset=utf-8"
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.FormatInt(f.Size, 10))
	h.Set("Content-Security-Policy", fileCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-File-Sha256", f.SHA256)
	h.Set("Cache-Control", "no-cache")
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": path.Base(f.Path)}))
	io.Copy(w, fh)
}

func (s *server) writeFile(w http.ResponseWriter, r *http.Request, roomID string, notify bool) {
	r.Body = http.MaxBytesReader(w, r.Body, files.MaxFileSize+1)
	f, err := s.Files.Write(roomID, r.URL.Query().Get("path"), r.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) || strings.Contains(err.Error(), "larger than") {
			writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "files are limited to 50 MB")
			return
		}
		s.fileError(w, err)
		return
	}
	if notify {
		s.Dispatcher.NotifyFilesChanged(roomID)
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *server) deleteFile(w http.ResponseWriter, r *http.Request, roomID string, notify bool) {
	if err := s.Files.Delete(roomID, r.URL.Query().Get("path")); err != nil {
		s.fileError(w, err)
		return
	}
	if notify {
		s.Dispatcher.NotifyFilesChanged(roomID)
	}
	w.WriteHeader(http.StatusNoContent)
}
