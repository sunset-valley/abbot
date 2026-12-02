package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/gmail"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// The mail app's inbox, read from the mail cache only: the server polls
// every Gmail inbox into it every five minutes. Its search asks Gmail
// (mailsearch.go), so it reaches all mail, not just what is cached.

const (
	inboxDefault = 50
	inboxMax     = 200
)

type mailAccount struct {
	ID       string    `json:"id"`
	Account  string    `json:"account"`
	Status   string    `json:"status"`
	Unread   int       `json:"unread"`
	PolledAt time.Time `json:"polled_at"`
}

type inboxMessage struct {
	ConnectionID   string    `json:"connection_id"`
	Account        string    `json:"account"`
	ID             string    `json:"id"`
	ThreadID       string    `json:"thread_id"`
	From           string    `json:"from"`
	To             string    `json:"to"`
	Subject        string    `json:"subject"`
	Snippet        string    `json:"snippet"`
	ReceivedAt     time.Time `json:"received_at"`
	Unread         bool      `json:"unread"`
	Starred        bool      `json:"starred"`
	HasAttachments bool      `json:"has_attachments"`
	Important      *bool     `json:"important,omitempty"`
	Summary        string    `json:"summary,omitempty"`
	// Where the message is, for search results outside the inbox.
	InInbox bool `json:"in_inbox"`
	Sent    bool `json:"sent"`
	Draft   bool `json:"draft"`
}

func toInboxMessage(m store.MailMessage, account string) inboxMessage {
	return inboxMessage{
		ConnectionID: m.ConnectionID, Account: account, ID: m.ID, ThreadID: m.ThreadID,
		From: m.From, To: m.To, Subject: m.Subject, Snippet: m.Snippet, ReceivedAt: m.ReceivedAt,
		Unread: m.HasLabel("UNREAD"), Starred: m.HasLabel("STARRED"), HasAttachments: len(m.Attachments) > 0,
		Important: m.Important, Summary: m.Summary,
		InInbox: m.HasLabel("INBOX"), Sent: m.HasLabel("SENT"), Draft: m.HasLabel("DRAFT"),
	}
}

type mailInbox struct {
	dispatch.MailPollState
	Accounts []mailAccount  `json:"accounts"`
	Messages []inboxMessage `json:"messages"`
	More     bool           `json:"more"`
}

func (s *server) mailInbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	limit := inboxDefault
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > inboxMax {
			writeError(w, http.StatusBadRequest, "INVALID_LIMIT", fmt.Sprintf("limit must be 1 to %d", inboxMax))
			return
		}
		limit = n
	}
	var before time.Time
	if v := q.Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_BEFORE", "before must be an RFC 3339 time")
			return
		}
		before = t
	}
	conns, err := s.Store.Connections(ctx)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	unread, err := s.Store.InboxUnread(ctx)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	out := mailInbox{MailPollState: s.Dispatcher.MailPollInfo(), Accounts: []mailAccount{}, Messages: []inboxMessage{}}
	accounts := map[string]string{}
	for _, c := range conns {
		if c.Kind != store.ConnGmail {
			continue
		}
		p, err := s.Store.GetMailPoll(ctx, c.ID)
		if err != nil {
			writeInternal(w, s.Logger, err)
			return
		}
		accounts[c.ID] = c.Account
		out.Accounts = append(out.Accounts, mailAccount{ID: c.ID, Account: c.Account, Status: c.Status, Unread: unread[c.ID], PolledAt: p.PolledAt})
	}
	connID := q.Get("connection")
	if _, ok := accounts[connID]; connID != "" && !ok {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such Gmail connection")
		return
	}
	unreadOnly := q.Get("unread") == "1"
	msgs, err := s.Store.InboxMail(ctx, connID, before, limit+1, unreadOnly)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	if len(msgs) > limit {
		msgs, out.More = msgs[:limit], true
	}
	for _, m := range msgs {
		acct, ok := accounts[m.ConnectionID]
		if !ok {
			continue
		}
		out.Messages = append(out.Messages, toInboxMessage(m, acct))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) mailRefresh(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	st, err := s.Dispatcher.RefreshMail(ctx)
	if errors.Is(err, dispatch.ErrRefreshTooSoon) {
		wait := max(1, int(math.Ceil(time.Until(st.NextRefreshAt).Seconds())))
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		writeError(w, http.StatusTooManyRequests, "TOO_SOON", fmt.Sprintf("Mail was checked less than a minute ago; try again in %d s.", wait))
		return
	}
	if err != nil {
		writeError(w, http.StatusGatewayTimeout, "MAIL_TIMEOUT", "checking mail took too long")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) mailTrash(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MessageIDs []string `json:"message_ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	st, err := s.Dispatcher.MailTrash(ctx, r.PathValue("id"), req.MessageIDs)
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
