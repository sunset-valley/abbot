package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func (s *server) registerActivityRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/search", s.owner(s.search))
	mux.HandleFunc("GET /api/usage", s.owner(s.usage))
	mux.HandleFunc("GET /api/usage/summary", s.owner(s.usageSummary))
	mux.HandleFunc("GET /api/turns", s.owner(s.listTurns))
	mux.HandleFunc("POST /api/computers/{id}/token", s.owner(s.rotateToken))
}

// ---- Login rate limit ----

const (
	loginWindow    = 10 * time.Minute
	loginPerIP     = 10 // wrong passwords per address per window
	loginMaxTracks = 10000
)

// loginLimiter counts wrong passwords per client address. There is no
// overall cap: it would let anyone lock the owner out. Each wrong password
// also costs half a second.
type loginLimiter struct {
	mu   sync.Mutex
	byIP map[string][]time.Time
}

func newLoginLimiter() *loginLimiter { return &loginLimiter{byIP: map[string][]time.Time{}} }

func recent(ts []time.Time, now time.Time) []time.Time {
	i := 0
	for i < len(ts) && now.Sub(ts[i]) > loginWindow {
		i++
	}
	return ts[i:]
}

func (l *loginLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.byIP[ip] = recent(l.byIP[ip], time.Now())
	return len(l.byIP[ip]) < loginPerIP
}

func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.byIP) > loginMaxTracks {
		l.byIP = map[string][]time.Time{}
	}
	l.byIP[ip] = append(l.byIP[ip], now)
}

// clientIP is the address the proxy saw: the last X-Forwarded-For entry
// (added by Traefik; earlier entries are whatever the client claimed), or
// the connection's address without a proxy.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---- Search ----

type messageHit struct {
	store.Message
	RoomName string `json:"room_name"`
}

type fileHit struct {
	RoomID   string `json:"room_id"`
	RoomName string `json:"room_name"`
	Path     string `json:"path"`
}

// search finds messages by text and room files by path.
func (s *server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"messages": []messageHit{}, "files": []fileHit{}})
		return
	}
	rooms, err := s.Store.ListRooms(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	names := map[string]string{}
	for _, room := range rooms {
		names[room.ID] = room.Label()
	}
	msgs, err := s.Store.SearchMessages(r.Context(), q, 50)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	hits := make([]messageHit, len(msgs))
	for i, m := range msgs {
		hits[i] = messageHit{Message: m, RoomName: names[m.RoomID]}
	}
	lower := strings.ToLower(q)
	fileHits := []fileHit{}
	for _, room := range rooms {
		list, err := s.Files.List(room.ID)
		if err != nil {
			continue
		}
		for _, f := range list {
			if strings.Contains(strings.ToLower(f.Path), lower) && len(fileHits) < 50 {
				fileHits = append(fileHits, fileHit{RoomID: room.ID, RoomName: room.Label(), Path: f.Path})
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": hits, "files": fileHits})
}

// ---- Usage and activity ----

// usageSince reads the days parameter: the start of the window, or zero for
// all time. ok is false after writing an error.
func usageSince(w http.ResponseWriter, r *http.Request) (since time.Time, ok bool) {
	if d := r.URL.Query().Get("days"); d != "" {
		n, err := strconv.Atoi(d)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "INVALID_DAYS", "days must be a positive number")
			return since, false
		}
		since = time.Now().AddDate(0, 0, -n)
	}
	return since, true
}

func (s *server) usage(w http.ResponseWriter, r *http.Request) {
	since, ok := usageSince(w, r)
	if !ok {
		return
	}
	u, err := s.Store.Usage(r.Context(), since)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// usageSummary is the usage page's data. tz is the viewer's offset in
// minutes east of UTC, so days are their calendar days.
func (s *server) usageSummary(w http.ResponseWriter, r *http.Request) {
	since, ok := usageSince(w, r)
	if !ok {
		return
	}
	tz := 0
	if v := r.URL.Query().Get("tz"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < -14*60 || n > 14*60 {
			writeError(w, http.StatusBadRequest, "INVALID_TZ", "tz must be minutes east of UTC")
			return
		}
		tz = n
	}
	u, err := s.Store.Summary(r.Context(), since, tz)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *server) listTurns(w http.ResponseWriter, r *http.Request) {
	turns, err := s.Store.ListTurns(r.Context(), r.URL.Query().Get("agent_id"), 100)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, turns)
}

// rotateToken replaces a computer's token through its live connection.
func (s *server) rotateToken(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetComputer(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "COMPUTER_NOT_FOUND", "computer not found")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	switch err := s.Dispatcher.RotateToken(ctx, c.ID); {
	case errors.Is(err, dispatch.ErrOffline):
		writeError(w, http.StatusConflict, "COMPUTER_OFFLINE", "the computer must be online to get a new token")
	case err != nil:
		writeError(w, http.StatusBadGateway, "ROTATE_FAILED", err.Error())
	default:
		s.Logger.Info("computer.token_rotated", "computer_id", c.ID)
		w.WriteHeader(http.StatusNoContent)
	}
}
