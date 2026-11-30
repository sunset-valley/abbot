package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// Limits on room memory written by the owner.
const (
	maxBrief = 4000
	maxNote  = 2000
)

func (s *server) registerNoteRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/rooms/{id}/notes", s.owner(s.listNotes))
	mux.HandleFunc("POST /api/rooms/{id}/notes", s.owner(s.addNote))
	mux.HandleFunc("PATCH /api/rooms/{id}/notes/{note}", s.owner(s.editNote))
	mux.HandleFunc("DELETE /api/rooms/{id}/notes/{note}", s.owner(s.deleteNote))

	// botd: the read-only room memory folder, and the bot MCP server's tools.
	mux.HandleFunc("GET /api/daemon/rooms/{id}/memory", s.daemonRoom(s.daemonRoomMemory))
	mux.HandleFunc("GET /api/daemon/turns/{turn}/tools", s.daemonTools)
	mux.HandleFunc("POST /api/daemon/turns/{turn}/tools/{name}", s.daemonCallTool)
}

// roomWithMemory resolves a room that has room memory (not a DM).
func (s *server) roomWithMemory(w http.ResponseWriter, r *http.Request) (store.Room, bool) {
	room, ok := s.room(w, r)
	if ok && room.IsDM() {
		writeError(w, http.StatusConflict, "DM_NO_NOTES", "a direct message has no room notes")
		return room, false
	}
	return room, ok
}

func (s *server) listNotes(w http.ResponseWriter, r *http.Request) {
	room, ok := s.roomWithMemory(w, r)
	if !ok {
		return
	}
	notes, err := s.Store.RoomNotes(r.Context(), room.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, notes)
}

func noteBody(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req struct {
		Body string `json:"body"`
	}
	if !decode(w, r, &req) {
		return "", false
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || len([]rune(body)) > maxNote {
		writeError(w, http.StatusBadRequest, "INVALID_NOTE", "a note must be 1 to 2000 characters")
		return "", false
	}
	return body, true
}

func (s *server) addNote(w http.ResponseWriter, r *http.Request) {
	room, ok := s.roomWithMemory(w, r)
	if !ok {
		return
	}
	body, ok := noteBody(w, r)
	if !ok {
		return
	}
	n, err := s.Store.AddNote(r.Context(), store.Note{RoomID: room.ID, AuthorKind: "owner", AuthorName: "owner", Body: body})
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.Dispatcher.PublishNotes(room.ID)
	writeJSON(w, http.StatusCreated, n)
}

func (s *server) editNote(w http.ResponseWriter, r *http.Request) {
	room, ok := s.roomWithMemory(w, r)
	if !ok {
		return
	}
	body, ok := noteBody(w, r)
	if !ok {
		return
	}
	id := r.PathValue("note")
	if err := s.Store.UpdateNote(r.Context(), room.ID, id, body); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOTE_NOT_FOUND", "no such note")
		return
	} else if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	n, err := s.Store.GetNote(r.Context(), room.ID, id)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.Dispatcher.PublishNotes(room.ID)
	writeJSON(w, http.StatusOK, n)
}

func (s *server) deleteNote(w http.ResponseWriter, r *http.Request) {
	room, ok := s.roomWithMemory(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteNote(r.Context(), room.ID, r.PathValue("note")); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOTE_NOT_FOUND", "no such note")
		return
	} else if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.Dispatcher.PublishNotes(room.ID)
	w.WriteHeader(http.StatusNoContent)
}

// briefNotice is the system message that announces a brief change, so
// agents that resume a session see it with the other new messages. Empty
// when the brief did not change.
func briefNotice(old, brief string) string {
	if brief == old {
		return ""
	}
	if brief == "" {
		return "The owner cleared the room's brief."
	}
	return "The owner updated the room's brief:\n\n" + brief
}

// roomMemoryFiles renders a room's memory as the files botd writes into the
// agents' read-only room memory folder.
func (s *server) roomMemoryFiles(r *http.Request, room store.Room) (map[string]string, error) {
	notes, err := s.Store.RoomNotes(r.Context(), room.ID)
	if err != nil {
		return nil, err
	}
	tasks, err := s.Store.RoomTasks(r.Context(), room.ID)
	if err != nil {
		return nil, err
	}
	agents, err := s.Store.ListAgents(r.Context())
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	brief := strings.TrimSpace(room.Brief)
	if brief == "" {
		brief = "No brief yet."
	}
	return map[string]string{
		"brief.md": "# Brief\n\n" + brief + "\n",
		"notes.md": store.NotesMarkdown(notes),
		"tasks.md": store.TasksMarkdown(tasks, func(id string) string { return names[id] }),
	}, nil
}

func (s *server) daemonRoomMemory(w http.ResponseWriter, r *http.Request, roomID string, _ bool) {
	room, err := s.Store.GetRoom(r.Context(), roomID)
	if err != nil {
		writeError(w, http.StatusNotFound, "ROOM_NOT_FOUND", "no such room")
		return
	}
	if room.IsDM() {
		writeJSON(w, http.StatusOK, map[string]any{"files": map[string]string{}})
		return
	}
	files, err := s.roomMemoryFiles(r, room)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *server) daemonTools(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.daemonComputer(w, r)
	if !ok {
		return
	}
	tools, err := s.Dispatcher.TurnTools(r.Context(), computer.ID, r.PathValue("turn"))
	if errors.Is(err, dispatch.ErrNoTurn) {
		writeError(w, http.StatusForbidden, "TURN_NOT_RUNNING", err.Error())
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": tools})
}

// daemonCallTool runs one tool call. A tool's own failure is a 200 with an
// error text, which botd hands to the agent; only an unknown turn is refused.
func (s *server) daemonCallTool(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.daemonComputer(w, r)
	if !ok {
		return
	}
	args, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "TOO_LARGE", "tool arguments are limited to 64 KB")
		return
	}
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	text, err := s.Dispatcher.CallTool(r.Context(), computer.ID, r.PathValue("turn"), r.PathValue("name"), args)
	if errors.Is(err, dispatch.ErrNoTurn) {
		writeError(w, http.StatusForbidden, "TURN_NOT_RUNNING", err.Error())
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": text})
}

// publishMessage announces a message the API saved itself.
func (s *server) publishMessage(m store.Message) {
	s.Hub.Publish(hub.Event{Type: dispatch.EventMessageCreated, Data: m})
}
