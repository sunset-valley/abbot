package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// TestMailApp covers the mail app: the inbox poll, its rate limit, new
// mail announcements, and the inbox read from the cache.
func TestMailApp(t *testing.T) {
	g := newFakeMail(t)
	var h *hub.Hub
	e := newEnvWith(t, "", func(o *Options) {
		o.Gmail = g.client()
		o.Dispatcher.Gmail = o.Gmail
		h = o.Hub
	})
	e.login()
	ctx := context.Background()
	conn, err := e.store.SaveConnection(ctx, store.Connection{Kind: store.ConnGmail, Account: "me@example.com", RefreshToken: "rt1", AccessToken: "at1", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	// Mail an agent cached that is not in the inbox stays out of it.
	e.store.SaveMail(ctx, store.MailMessage{ConnectionID: conn.ID, ID: "sent1", ReceivedAt: time.Now(), Subject: "Sent", Labels: []string{"SENT"}})
	frames, stop := h.Subscribe()
	defer stop()
	newMail := func() []map[string]any {
		var out []map[string]any
		for {
			select {
			case f := <-frames:
				if f.Type == "mail.new" {
					var v map[string]any
					json.Unmarshal(f.JSON, &v)
					out = append(out, v)
				}
			default:
				return out
			}
		}
	}

	type inbox struct {
		PolledAt      time.Time `json:"polled_at"`
		NextRefreshAt time.Time `json:"next_refresh_at"`
		Accounts      []struct {
			ID     string `json:"id"`
			Unread int    `json:"unread"`
		} `json:"accounts"`
		Messages []struct {
			ID         string    `json:"id"`
			Account    string    `json:"account"`
			Subject    string    `json:"subject"`
			Unread     bool      `json:"unread"`
			ReceivedAt time.Time `json:"received_at"`
		} `json:"messages"`
		More bool `json:"more"`
	}
	var in inbox
	if code := e.do("GET", "/api/mail", nil, &in); code != http.StatusOK || len(in.Messages) != 0 || len(in.Accounts) != 1 || !in.PolledAt.IsZero() {
		t.Fatalf("before polling: %d %+v", code, in)
	}

	// The first poll fills the cache and announces nothing.
	if code := e.do("POST", "/api/mail/refresh", nil, nil); code != http.StatusOK {
		t.Fatalf("refresh: %d", code)
	}
	if n := newMail(); len(n) != 0 {
		t.Fatalf("first poll announced %v", n)
	}
	e.do("GET", "/api/mail", nil, &in)
	if len(in.Messages) != 2 || in.Messages[0].ID != "m1" || in.Messages[0].Account != "me@example.com" || !in.Messages[0].Unread || in.Accounts[0].Unread != 2 || in.PolledAt.IsZero() {
		t.Fatalf("inbox: %+v", in)
	}
	e.do("GET", "/api/mail?limit=1", nil, &in)
	if len(in.Messages) != 1 || !in.More {
		t.Fatalf("page: %+v", in)
	}
	e.do("GET", "/api/mail?limit=5&before="+url.QueryEscape(in.Messages[0].ReceivedAt.Format(time.RFC3339Nano)), nil, &in)
	if len(in.Messages) != 1 || in.Messages[0].ID != "m2" || in.More {
		t.Fatalf("next page: %+v", in)
	}

	// A second poll within the minute is refused.
	if code := e.do("POST", "/api/mail/refresh", nil, nil); code != http.StatusTooManyRequests {
		t.Fatalf("second refresh: %d", code)
	}

	// New unread mail is announced once.
	e.dispatch.MailRefreshEvery = time.Nanosecond
	g.mu.Lock()
	g.labels["m3"] = []string{"INBOX", "UNREAD"}
	g.received["m3"] = time.Now()
	g.extra = []string{"m3"}
	g.mu.Unlock()
	if code := e.do("POST", "/api/mail/refresh", nil, nil); code != http.StatusOK {
		t.Fatalf("third refresh: %d", code)
	}
	n := newMail()
	if len(n) != 1 || n[0]["count"] != float64(1) || n[0]["connection_id"] != conn.ID {
		t.Fatalf("announced %v", n)
	}
	if code := e.do("POST", "/api/mail/refresh", nil, nil); code != http.StatusOK {
		t.Fatalf("fourth refresh: %d", code)
	}
	if n := newMail(); len(n) != 0 {
		t.Fatalf("announced again: %v", n)
	}

	// Archiving and trashing take mail out of the inbox.
	if code := e.do("POST", "/api/connections/"+conn.ID+"/gmail/modify", map[string]any{"message_ids": []string{"m1"}, "remove": []string{"INBOX"}}, nil); code != http.StatusOK {
		t.Fatalf("archive: %d", code)
	}
	if code := e.do("POST", "/api/connections/"+conn.ID+"/gmail/trash", map[string]any{"message_ids": []string{"m2"}}, nil); code != http.StatusOK {
		t.Fatalf("trash: %d", code)
	}
	e.do("GET", "/api/mail?connection="+conn.ID, nil, &in)
	if len(in.Messages) != 1 || in.Messages[0].ID != "m3" || in.Accounts[0].Unread != 1 {
		t.Fatalf("after archive and trash: %+v", in)
	}
	if code := e.do("GET", "/api/mail?connection=nope", nil, nil); code != http.StatusNotFound {
		t.Fatalf("unknown connection: %d", code)
	}
}
