package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// The mail app's search: Gmail's own search over all of an account's mail
// (inbox, archived, sent; Gmail leaves out spam and trash unless asked),
// in one account or every one at once.

const maxSearchQuery = 500

type mailSearchFailure struct {
	ConnectionID string `json:"connection_id"`
	Account      string `json:"account"`
	Error        string `json:"error"`
}

type mailSearchResult struct {
	Messages []inboxMessage `json:"messages"`
	// Cursor asks for the next page; empty on the last.
	Cursor string              `json:"cursor,omitempty"`
	More   bool                `json:"more"`
	Failed []mailSearchFailure `json:"failed"`
}

// A cursor holds each account's Gmail page token; an account missing from
// it has no more pages.
func encodeCursor(next map[string]string) string {
	if len(next) == 0 {
		return ""
	}
	b, _ := json.Marshal(next)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (map[string]string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, false
	}
	var next map[string]string
	if json.Unmarshal(b, &next) != nil || len(next) == 0 {
		return nil, false
	}
	return next, true
}

// searchQuery scopes what the owner typed: the parentheses keep an OR in it
// from escaping the Unread filter.
func searchQuery(q string, unreadOnly bool) string {
	if unreadOnly {
		return "(" + q + ") is:unread"
	}
	return q
}

func (s *server) mailSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	if text == "" || len([]rune(text)) > maxSearchQuery {
		writeError(w, http.StatusBadRequest, "INVALID_QUERY", "q must be 1 to 500 characters")
		return
	}
	var pages map[string]string
	if v := q.Get("cursor"); v != "" {
		var ok bool
		if pages, ok = decodeCursor(v); !ok {
			writeError(w, http.StatusBadRequest, "INVALID_CURSOR", "cursor is not one this server gave")
			return
		}
	}
	query := searchQuery(text, q.Get("unread") == "1")
	connID := q.Get("connection")

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	conns, err := s.Store.Connections(ctx)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	var targets []store.Connection
	found := false
	for _, c := range conns {
		if c.Kind != store.ConnGmail || (connID != "" && c.ID != connID) {
			continue
		}
		found = true
		if pages != nil && pages[c.ID] == "" {
			continue // that account has no more pages
		}
		targets = append(targets, c)
	}
	if connID != "" && !found {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such Gmail connection")
		return
	}

	type result struct {
		conn store.Connection
		page dispatch.MailSearchPage
		err  error
	}
	results := make([]result, len(targets))
	var wg sync.WaitGroup
	for i, c := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			page, err := s.Dispatcher.MailSearch(ctx, c.ID, query, dispatch.MailSearchMax, pages[c.ID])
			results[i] = result{c, page, err}
		}()
	}
	wg.Wait()

	out := mailSearchResult{Messages: []inboxMessage{}, Failed: []mailSearchFailure{}}
	next := map[string]string{}
	var firstErr error
	for _, res := range results {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			s.Logger.Warn("mail.search_failed", "connection", res.conn.ID, "error", res.err)
			out.Failed = append(out.Failed, mailSearchFailure{ConnectionID: res.conn.ID, Account: res.conn.Account, Error: searchFailure(res.err)})
			continue
		}
		for _, m := range res.page.Messages {
			out.Messages = append(out.Messages, toInboxMessage(m, res.conn.Account))
		}
		if res.page.Next != "" {
			next[res.conn.ID] = res.page.Next
		}
	}
	// One account asked, or every account failed: answer with the error.
	if firstErr != nil && len(out.Failed) == len(targets) {
		s.mailError(w, firstErr)
		return
	}
	sort.SliceStable(out.Messages, func(i, j int) bool {
		return out.Messages[i].ReceivedAt.After(out.Messages[j].ReceivedAt)
	})
	out.Cursor = encodeCursor(next)
	out.More = out.Cursor != ""
	writeJSON(w, http.StatusOK, out)
}

// searchFailure says briefly why one account could not be searched.
func searchFailure(err error) string {
	switch {
	case errors.Is(err, dispatch.ErrReconnect):
		return "Google no longer accepts this connection; reconnect it in Settings → Gmail"
	case errors.Is(err, context.DeadlineExceeded):
		return "Gmail did not answer in time"
	default:
		return "Gmail could not search this account"
	}
}
