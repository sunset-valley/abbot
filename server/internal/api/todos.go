package api

import (
	"errors"
	"net/http"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func (s *server) registerTodoRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/todos", s.owner(s.listTodos))
	mux.HandleFunc("PATCH /api/todos/{id}", s.owner(s.updateTodo))
}

// listTodos returns open to-dos and those closed in the last 30 days.
func (s *server) listTodos(w http.ResponseWriter, r *http.Request) {
	todos, err := s.Store.Todos(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, todos)
}

// updateTodo ticks, dismisses or reopens a to-do.
func (s *server) updateTodo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if !decode(w, r, &req) {
		return
	}
	t, err := s.Dispatcher.SetTodo(r.Context(), r.PathValue("id"), req.Status)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "TODO_NOT_FOUND", "no such to-do")
	case errors.Is(err, dispatch.ErrBadTodoStatus):
		writeError(w, http.StatusBadRequest, "INVALID_TODO", err.Error())
	case err != nil:
		writeInternal(w, s.Logger, err)
	default:
		writeJSON(w, http.StatusOK, t)
	}
}
