package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/gmail"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// maxStateIDs caps one state request: a card holds at most 25 messages.
const maxStateIDs = 100

func (s *server) registerMailRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/connections/{id}/gmail/state", s.owner(s.mailState))
	mux.HandleFunc("POST /api/connections/{id}/gmail/modify", s.owner(s.mailModify))
	mux.HandleFunc("GET /api/connections/{id}/gmail/messages/{msg}/body", s.owner(s.mailBody))
	mux.HandleFunc("POST /api/connections/{id}/gmail/trash", s.owner(s.mailTrash))
	mux.HandleFunc("GET /api/mail", s.owner(s.mailInbox))
	mux.HandleFunc("GET /api/mail/search", s.owner(s.mailSearch))
	mux.HandleFunc("POST /api/mail/refresh", s.owner(s.mailRefresh))
	mux.HandleFunc("GET /api/mail/discussions", s.owner(s.mailDiscussions))
	mux.HandleFunc("POST /api/mail/discussions", s.owner(s.startMailDiscussion))
}

// mailError answers the errors the mail actions share.
func (s *server) mailError(w http.ResponseWriter, err error) {
	var apiErr *gmail.APIError
	switch {
	case errors.Is(err, dispatch.ErrNoGmail):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such Gmail connection")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Gmail has no such message")
	case errors.Is(err, dispatch.ErrReconnect):
		writeError(w, http.StatusConflict, "RECONNECT", "Google no longer accepts this connection; reconnect it in Settings → Gmail")
	case errors.As(err, &apiErr):
		writeError(w, http.StatusBadGateway, "GMAIL_ERROR", apiErr.Error())
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "GMAIL_TIMEOUT", "Gmail did not answer in time")
	default:
		writeInternal(w, s.Logger, err)
	}
}

func (s *server) mailState(w http.ResponseWriter, r *http.Request) {
	var ids []string
	for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > maxStateIDs {
		writeError(w, http.StatusBadRequest, "INVALID_IDS", "give 1 to 100 message IDs in ids")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	st, err := s.Dispatcher.MailState(ctx, r.PathValue("id"), ids)
	if err != nil {
		s.mailError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) mailModify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MessageIDs []string `json:"message_ids"`
		Add        []string `json:"add"`
		Remove     []string `json:"remove"`
	}
	if !decode(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	st, err := s.Dispatcher.MailModify(ctx, r.PathValue("id"), req.MessageIDs, req.Add, req.Remove)
	if err != nil {
		var apiErr *gmail.APIError
		if errors.Is(err, dispatch.ErrNoGmail) || errors.Is(err, dispatch.ErrReconnect) || errors.As(err, &apiErr) || errors.Is(err, context.DeadlineExceeded) {
			s.mailError(w, err)
			return
		}
		writeError(w, http.StatusBadRequest, "INVALID_CHANGE", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) mailBody(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	body, err := s.Dispatcher.MailBody(ctx, r.PathValue("id"), r.PathValue("msg"))
	if err != nil {
		s.mailError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}
