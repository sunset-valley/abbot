package api

import (
	"net/http"
	"strconv"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
)

func (s *server) registerTaskRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/rooms/{id}/tasks", s.owner(s.listTasks))
	mux.HandleFunc("POST /api/rooms/{id}/tasks", s.owner(s.createTask))
	mux.HandleFunc("PATCH /api/rooms/{id}/tasks/{num}", s.owner(s.updateTask))
}

func (s *server) listTasks(w http.ResponseWriter, r *http.Request) {
	room, ok := s.roomWithMemory(w, r)
	if !ok {
		return
	}
	tasks, err := s.Store.RoomTasks(r.Context(), room.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, tasks)
}

// taskFailed answers a refused change with its reason.
func (s *server) taskFailed(w http.ResponseWriter, err error) {
	if dispatch.IsTaskError(err) {
		writeError(w, http.StatusBadRequest, "INVALID_TASK", err.Error())
		return
	}
	writeInternal(w, s.Logger, err)
}

func (s *server) createTask(w http.ResponseWriter, r *http.Request) {
	room, ok := s.roomWithMemory(w, r)
	if !ok {
		return
	}
	var req struct {
		Title      string `json:"title"`
		Detail     string `json:"detail"`
		AssigneeID string `json:"assignee_id"`
		Deps       []int  `json:"deps"`
	}
	if !decode(w, r, &req) {
		return
	}
	t, err := s.Dispatcher.CreateTask(r.Context(), room, dispatch.TaskInput{Title: req.Title, Detail: req.Detail, Assignee: req.AssigneeID, Deps: req.Deps}, "owner")
	if err != nil {
		s.taskFailed(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *server) updateTask(w http.ResponseWriter, r *http.Request) {
	room, ok := s.roomWithMemory(w, r)
	if !ok {
		return
	}
	num, err := strconv.Atoi(r.PathValue("num"))
	if err != nil {
		writeError(w, http.StatusNotFound, "TASK_NOT_FOUND", "no such task")
		return
	}
	var req struct {
		Title      *string `json:"title"`
		Detail     *string `json:"detail"`
		AssigneeID *string `json:"assignee_id"`
		Status     *string `json:"status"`
		Deps       *[]int  `json:"deps"`
		Result     *string `json:"result"`
	}
	if !decode(w, r, &req) {
		return
	}
	t, err := s.Dispatcher.UpdateTask(r.Context(), room, num, dispatch.TaskPatch{
		Title: req.Title, Detail: req.Detail, Assignee: req.AssigneeID, Status: req.Status, Deps: req.Deps, Result: req.Result,
	})
	if err != nil {
		s.taskFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}
