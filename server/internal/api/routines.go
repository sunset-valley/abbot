package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func (s *server) registerRoutineRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/routines", s.owner(s.listRoutines))
	mux.HandleFunc("POST /api/routines", s.owner(s.createRoutine))
	mux.HandleFunc("POST /api/routines/preview", s.owner(s.previewRoutine))
	mux.HandleFunc("PATCH /api/routines/{id}", s.owner(s.updateRoutine))
	mux.HandleFunc("DELETE /api/routines/{id}", s.owner(s.deleteRoutine))
	mux.HandleFunc("POST /api/routines/{id}/run", s.owner(s.runRoutine))
	mux.HandleFunc("GET /api/routines/{id}/runs", s.owner(s.routineRuns))
	mux.HandleFunc("GET /api/settings/routines", s.owner(s.getRoutineSettings))
	mux.HandleFunc("PUT /api/settings/routines", s.owner(s.putRoutineSettings))
	mux.HandleFunc("PUT /api/settings/browser-timezone", s.owner(s.putBrowserTimeZone))
}

type routineView struct {
	store.Routine
	NextRuns []time.Time         `json:"next_runs"`
	Week     *store.RoutineUsage `json:"week"`
	Month    *store.RoutineUsage `json:"month"`
}

func emptyUsage(u *store.RoutineUsage) *store.RoutineUsage {
	if u == nil {
		return &store.RoutineUsage{Runs: map[string]int{}}
	}
	return u
}

// listRoutines returns every routine (or one conversation's, ?room_id=),
// with their next runs and usage over 7 and 30 days, and today's usage
// against the daily budget.
func (s *server) listRoutines(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now()
	rs, err := s.Store.Routines(ctx, r.URL.Query().Get("room_id"))
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	week, err := s.Store.RoutinesUsage(ctx, now.AddDate(0, 0, -7))
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	month, err := s.Store.RoutinesUsage(ctx, now.AddDate(0, 0, -30))
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	today, settings, err := s.Dispatcher.RoutineTokensToday(ctx, now)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	out := make([]routineView, len(rs))
	for i, rt := range rs {
		v := routineView{Routine: rt, NextRuns: []time.Time{}, Week: emptyUsage(week[rt.ID]), Month: emptyUsage(month[rt.ID])}
		if rt.Enabled {
			v.NextRuns = dispatch.NextRuns(rt, now, 3)
		}
		out[i] = v
	}
	writeJSON(w, http.StatusOK, map[string]any{"routines": out, "today": today, "settings": settings})
}

// routineFailed answers a refused change with its reason.
func (s *server) routineFailed(w http.ResponseWriter, err error) {
	switch {
	case dispatch.IsRoutineError(err):
		writeError(w, http.StatusBadRequest, "INVALID_ROUTINE", err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "ROUTINE_NOT_FOUND", "no such routine")
	case errors.Is(err, dispatch.ErrAgentBusy):
		writeError(w, http.StatusConflict, "AGENT_BUSY", err.Error())
	case errors.Is(err, dispatch.ErrBudgetUsed):
		writeError(w, http.StatusConflict, "BUDGET_USED", err.Error())
	case errors.Is(err, dispatch.ErrOffline):
		writeError(w, http.StatusConflict, "COMPUTER_OFFLINE", "the agent's computer is offline")
	default:
		writeInternal(w, s.Logger, err)
	}
}

func (s *server) createRoutine(w http.ResponseWriter, r *http.Request) {
	var req struct {
		dispatch.RoutineInput
		RoomID  string `json:"room_id"`
		AgentID string `json:"agent_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if _, err := s.Store.GetRoom(r.Context(), req.RoomID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ROOM_NOT_FOUND", "no such room")
			return
		}
		writeInternal(w, s.Logger, err)
		return
	}
	rt, err := s.Dispatcher.CreateRoutine(r.Context(), req.RoomID, req.AgentID, "owner", req.RoutineInput, time.Now())
	if err != nil {
		s.routineFailed(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rt)
}

func (s *server) updateRoutine(w http.ResponseWriter, r *http.Request) {
	var in dispatch.RoutineInput
	if !decode(w, r, &in) {
		return
	}
	rt, err := s.Dispatcher.UpdateRoutine(r.Context(), r.PathValue("id"), in, time.Now())
	if err != nil {
		s.routineFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rt)
}

func (s *server) deleteRoutine(w http.ResponseWriter, r *http.Request) {
	if err := s.Dispatcher.DeleteRoutine(r.Context(), r.PathValue("id")); err != nil {
		s.routineFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// runRoutine is "Run now".
func (s *server) runRoutine(w http.ResponseWriter, r *http.Request) {
	if err := s.Dispatcher.RunRoutineNow(r.Context(), r.PathValue("id")); err != nil {
		s.routineFailed(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *server) routineRuns(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.GetRoutine(r.Context(), r.PathValue("id")); err != nil {
		s.routineFailed(w, err)
		return
	}
	runs, err := s.Store.RoutineRuns(r.Context(), r.PathValue("id"), 50)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

// previewRoutine checks a schedule and returns its next three runs, so the
// form can show them before saving.
func (s *server) previewRoutine(w http.ResponseWriter, r *http.Request) {
	var in dispatch.RoutineInput
	if !decode(w, r, &in) {
		return
	}
	runs, err := s.Dispatcher.PreviewRoutine(r.Context(), in, time.Now(), 3)
	if err != nil {
		s.routineFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"next_runs": runs})
}

func (s *server) getRoutineSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, dispatch.LoadRoutineSettings(r.Context(), s.Store))
}

func (s *server) putRoutineSettings(w http.ResponseWriter, r *http.Request) {
	var c dispatch.RoutineSettings
	if !decode(w, r, &c) {
		return
	}
	if err := c.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_SETTING", err.Error())
		return
	}
	if err := dispatch.SaveRoutineSettings(r.Context(), s.Store, c); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, dispatch.LoadRoutineSettings(r.Context(), s.Store))
}

// putBrowserTimeZone records the zone the owner's browser is in; the web app
// reports it when it opens.
func (s *server) putBrowserTimeZone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TimeZone string `json:"timezone"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := dispatch.SaveBrowserTimeZone(r.Context(), s.Store, in.TimeZone); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_SETTING", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dispatch.LoadRoutineSettings(r.Context(), s.Store))
}
