package api

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/store"
)

// TestMailSearch covers the mail app's search: Gmail's search over all
// mail, the Unread scope, pages, and accounts that cannot be searched.
func TestMailSearch(t *testing.T) {
	g := newFakeMail(t)
	e := newEnvWith(t, "", func(o *Options) {
		o.Gmail = g.client()
		o.Dispatcher.Gmail = o.Gmail
	})
	e.login()
	ctx := context.Background()
	conn, err := e.store.SaveConnection(ctx, store.Connection{Kind: store.ConnGmail, Account: "me@example.com", RefreshToken: "rt1", AccessToken: "at1", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.labels["m2"] = []string{"SENT"} // not in the inbox
	g.mu.Unlock()

	type result struct {
		Messages []struct {
			ID      string `json:"id"`
			Account string `json:"account"`
			Subject string `json:"subject"`
			InInbox bool   `json:"in_inbox"`
			Sent    bool   `json:"sent"`
		} `json:"messages"`
		Cursor string `json:"cursor"`
		More   bool   `json:"more"`
		Failed []struct {
			Account string `json:"account"`
		} `json:"failed"`
	}
	lastQuery := func() string {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.queries[len(g.queries)-1]
	}

	// Every hit comes back, cached or not, newest first, with where it is.
	var res result
	if code := e.do("GET", "/api/mail/search?q="+url.QueryEscape("from:ann"), nil, &res); code != http.StatusOK {
		t.Fatalf("search: %d", code)
	}
	if len(res.Messages) != 3 || res.Messages[0].ID != "m1" || res.Messages[2].ID != "old" || res.More || res.Cursor != "" || len(res.Failed) != 0 {
		t.Fatalf("results: %+v", res)
	}
	if m := res.Messages[0]; !m.InInbox || m.Sent || m.Account != "me@example.com" || m.Subject != "Subject m1" {
		t.Fatalf("first: %+v", m)
	}
	if m := res.Messages[1]; m.InInbox || !m.Sent {
		t.Fatalf("sent: %+v", m)
	}
	if q := lastQuery(); q != "from:ann" {
		t.Fatalf("query %q", q)
	}

	// Unread scopes the query without letting an OR escape it.
	e.do("GET", "/api/mail/search?unread=1&connection="+conn.ID+"&q="+url.QueryEscape("a OR b"), nil, &res)
	if q := lastQuery(); q != "(a OR b) is:unread" {
		t.Fatalf("unread query %q", q)
	}

	// Pages follow the cursor.
	e.do("GET", "/api/mail/search?q=paged", nil, &res)
	if len(res.Messages) != 2 || !res.More || res.Cursor == "" {
		t.Fatalf("page 1: %+v", res)
	}
	e.do("GET", "/api/mail/search?q=paged&cursor="+url.QueryEscape(res.Cursor), nil, &res)
	if len(res.Messages) != 1 || res.Messages[0].ID != "old" || res.More {
		t.Fatalf("page 2: %+v", res)
	}

	// An account that needs reconnecting is reported; the others answer.
	if _, err := e.store.SaveConnection(ctx, store.Connection{Kind: store.ConnGmail, Account: "old@example.com", Status: store.ConnReconnect, RefreshToken: "rt2"}); err != nil {
		t.Fatal(err)
	}
	e.do("GET", "/api/mail/search?q=x", nil, &res)
	if len(res.Messages) != 3 || len(res.Failed) != 1 || res.Failed[0].Account != "old@example.com" {
		t.Fatalf("with a broken account: %+v", res)
	}

	// Bad requests.
	for _, path := range []string{"/api/mail/search", "/api/mail/search?q=%20", "/api/mail/search?q=x&cursor=nope"} {
		if code := e.do("GET", path, nil, nil); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", path, code)
		}
	}
	if code := e.do("GET", "/api/mail/search?q=x&connection=nope", nil, nil); code != http.StatusNotFound {
		t.Fatalf("unknown connection: %d", code)
	}
}
