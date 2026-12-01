package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestRSSApp(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var room store.Room
	e.do("POST", "/api/rooms", map[string]string{"name": "News"}, &room)
	var ada store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &ada)
	e.do("PUT", "/api/rooms/"+room.ID+"/agents/"+ada.ID, nil, nil)

	// Feeds need a valid, unique slug and a title.
	type feed struct {
		store.RSSFeed
		URL string `json:"url"`
	}
	var x feed
	if code := e.do("POST", "/api/apps/rss/feeds", map[string]string{"slug": "Bad Slug", "title": "X"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad slug: %d", code)
	}
	if code := e.do("POST", "/api/apps/rss/feeds", map[string]string{"slug": "x", "title": "X picks"}, &x); code != http.StatusCreated {
		t.Fatalf("create feed: %d", code)
	}
	if code := e.do("POST", "/api/apps/rss/feeds", map[string]string{"slug": "x", "title": "again"}, nil); code != http.StatusConflict {
		t.Fatalf("duplicate slug: %d", code)
	}
	if !strings.HasPrefix(x.URL, e.srv.URL+"/rss/x.xml?token=") {
		t.Fatalf("feed url %q", x.URL)
	}

	// Without the token, or with a wrong one, a feed is not there.
	for _, u := range []string{"/rss/x.xml", "/rss/x.xml?token=", "/rss/x.xml?token=nope", "/rss/x?token=nope"} {
		if code, _ := get(t, e.srv.URL+u); code != http.StatusNotFound {
			t.Fatalf("%s: %d", u, code)
		}
	}
	if code, body := get(t, x.URL); code != http.StatusOK || !strings.Contains(body, "<title>X picks</title>") {
		t.Fatalf("empty feed: %d %s", code, body)
	}

	// An agent without the app has no RSS tools.
	e.do("POST", "/api/rooms/"+room.ID+"/messages", map[string]string{"body": "@Ada publish"}, nil)
	start := daemon.expectStart()
	tools := "/api/daemon/turns/" + start.TurnID + "/tools"
	call := func(name, args string) string {
		res := e.raw("POST", tools+"/"+name, token, args)
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	res := e.raw("GET", tools, token, "")
	body, _ := io.ReadAll(res.Body)
	if strings.Contains(string(body), "rss_publish") {
		t.Fatalf("tools without the app: %s", body)
	}
	if out := call("rss_publish", `{}`); !strings.Contains(out, "unknown tool") {
		t.Fatalf("rss_publish without the app: %s", out)
	}

	// Granted, it lists feeds and publishes; the same source_id again is
	// unchanged, and changed content raises the revision, keeping the guid.
	var app struct {
		Agents []string `json:"agents"`
	}
	if code := e.do("PUT", "/api/apps/rss/agents", map[string][]string{"agent_ids": {ada.ID}}, &app); code != 200 || len(app.Agents) != 1 {
		t.Fatalf("grant: %d %+v", code, app)
	}
	res = e.raw("GET", tools, token, "")
	body, _ = io.ReadAll(res.Body)
	if !strings.Contains(string(body), "rss_publish") {
		t.Fatalf("tools with the app: %s", body)
	}
	if out := call("rss_feeds", `{}`); !strings.Contains(out, "x: X picks (0 entries)") {
		t.Fatalf("rss_feeds: %s", out)
	}
	entry := `{"feed":"x","source_id":"x:digest:2026-12-01","title":"X精选｜AI","summary":"## 主线\n**粗体** [原帖](https://x.com/a/status/1)\n\n<script>alert(1)</script>","url":"https://x.com/a/status/1"}`
	parse := func(out string) map[string]any {
		var r struct {
			Text string `json:"text"`
		}
		json.Unmarshal([]byte(out), &r)
		var m map[string]any
		if err := json.Unmarshal([]byte(r.Text), &m); err != nil {
			t.Fatalf("result %s", out)
		}
		return m
	}
	first := parse(call("rss_publish", entry))
	if first["status"] != "published" || first["revision"] != 1.0 {
		t.Fatalf("publish %+v", first)
	}
	if again := parse(call("rss_publish", entry)); again["status"] != "unchanged" {
		t.Fatalf("republish %+v", again)
	}
	changed := parse(call("rss_publish", strings.Replace(entry, "AI", "AI 2", 1)))
	if changed["status"] != "updated" || changed["revision"] != 2.0 || changed["guid"] != first["guid"] {
		t.Fatalf("update %+v vs %+v", changed, first)
	}
	if out := parse(call("rss_entry", `{"feed":"x","source_id":"x:digest:2026-12-01"}`)); out["status"] != "found" || out["revision"] != 2.0 {
		t.Fatalf("rss_entry %+v", out)
	}
	if out := call("rss_publish", `{"feed":"nope","source_id":"a","title":"t","summary":"s"}`); !strings.Contains(out, `no feed`) {
		t.Fatalf("unknown feed: %s", out)
	}
	if out := call("rss_publish", `{"feed":"x","source_id":"b","title":"t","summary":"s","url":"javascript:alert(1)"}`); !strings.Contains(out, `"error"`) {
		t.Fatalf("bad url accepted: %s", out)
	}
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Done."})

	// The feed serves the entry as HTML, without raw HTML from the summary.
	code, feedBody := get(t, x.URL)
	if code != 200 || !strings.Contains(feedBody, "X精选｜AI 2") || !strings.Contains(feedBody, "<strong>粗体</strong>") ||
		!strings.Contains(feedBody, `<h2>主线</h2>`) || strings.Contains(feedBody, "<script>") ||
		!strings.Contains(feedBody, `<guid isPermaLink="false">abbot:x:`+first["guid"].(string)+`</guid>`) {
		t.Fatalf("feed %s", feedBody)
	}

	// The owner sees and deletes entries.
	var entries struct {
		Entries []store.RSSEntry `json:"entries"`
	}
	e.do("GET", "/api/apps/rss/feeds/"+x.ID+"/entries", nil, &entries)
	if len(entries.Entries) != 1 || entries.Entries[0].AgentID != ada.ID || entries.Entries[0].Revision != 2 {
		t.Fatalf("entries %+v", entries)
	}

	// A new token retires the old URLs.
	var tok struct {
		Token string `json:"token"`
	}
	e.do("POST", "/api/apps/rss/token", nil, &tok)
	if code, _ := get(t, x.URL); code != http.StatusNotFound {
		t.Fatalf("old token still works: %d", code)
	}
	if code, _ := get(t, e.srv.URL+"/rss/x.xml?token="+tok.Token); code != 200 {
		t.Fatalf("new token: %d", code)
	}

	if code := e.do("DELETE", "/api/apps/rss/entries/"+entries.Entries[0].ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete entry: %d", code)
	}
	if code := e.do("DELETE", "/api/apps/rss/feeds/"+x.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete feed: %d", code)
	}
	if code, _ := get(t, e.srv.URL+"/rss/x.xml?token="+tok.Token); code != http.StatusNotFound {
		t.Fatalf("deleted feed: %d", code)
	}

	// The feeds need no session, but the owner API does.
	e.do("DELETE", "/api/session", nil, nil)
	if code := e.do("GET", "/api/apps/rss", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("rss settings without a session: %d", code)
	}
}
