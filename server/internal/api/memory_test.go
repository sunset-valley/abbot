package api

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func TestAgentMemory(t *testing.T) {
	e := newEnv(t, "")
	e.login()
	computerID, daemon := e.pairAndConnect()
	token := e.lastToken
	var ada store.Agent
	e.do("POST", "/api/agents", map[string]string{"computer_id": computerID, "name": "Ada", "provider": "opencode"}, &ada)
	files := "/api/daemon/agents/" + ada.ID + "/memory/files"

	// Outside a turn botd may read but not write.
	if res := e.raw("GET", files, token, ""); res.StatusCode != 200 {
		t.Fatalf("daemon list: %d", res.StatusCode)
	}
	if res := e.raw("PUT", files+"/content?path=index.md", token, "x"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("write outside a turn: %d", res.StatusCode)
	}

	// During one of Ada's turns her computer writes her memory.
	var dm store.Room
	e.do("GET", "/api/agents/"+ada.ID+"/dm", nil, &dm)
	e.do("POST", "/api/rooms/"+dm.ID+"/messages", map[string]string{"body": "I like short answers."}, nil)
	start := daemon.expectStart()
	if res := e.raw("PUT", files+"/content?path=index.md", token, "- [Owner](owner.md): preferences\n"); res.StatusCode != 200 {
		t.Fatalf("write during a turn: %d", res.StatusCode)
	}
	e.raw("PUT", files+"/content?path=owner.md", token, "# Owner\n\nLikes short answers.\n")
	daemon.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: start.TurnID, Text: "Noted."})
	e.waitMessage(dm.ID, func(ms []store.Message) bool { return len(ms) == 2 && ms[1].Status == store.StatusComplete })
	// The turn is released right after its message completes.
	for i := 0; ; i++ {
		res := e.raw("PUT", files+"/content?path=late.md", token, "x")
		if res.StatusCode == http.StatusForbidden {
			break
		}
		if i == 50 {
			t.Fatalf("write after the turn: %d", res.StatusCode)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A write that raced the release may have landed; drop it.
	e.do("DELETE", "/api/agents/"+ada.ID+"/memory/page?path=late.md", nil, nil)

	// Memory is not the shared wiki, in either direction.
	var wiki []store.WikiPage
	e.do("GET", "/api/wiki", nil, &wiki)
	if len(wiki) != 0 {
		t.Fatalf("memory leaked into the wiki: %+v", wiki)
	}
	if res := e.raw("GET", "/api/daemon/wiki/files/content?path=owner.md", token, ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("memory served as wiki: %d", res.StatusCode)
	}

	// The owner browses, edits, sees history and restores.
	base := "/api/agents/" + ada.ID + "/memory"
	var pages []store.WikiPage
	e.do("GET", base, nil, &pages)
	if len(pages) != 2 || pages[1].Path != "owner.md" || pages[1].Author != store.WikiAgent {
		t.Fatalf("pages %+v", pages)
	}
	var page store.WikiRevision
	e.do("PUT", base+"/page?path=owner.md", map[string]string{"body": "# Owner\n\nLikes very short answers.\n"}, &page)
	if page.Author != store.WikiOwner || page.Scope != store.AgentScope(ada.ID) {
		t.Fatalf("owner edit %+v", page)
	}
	var hist []store.WikiRevision
	e.do("GET", base+"/history?path=owner.md", nil, &hist)
	if len(hist) != 2 || hist[1].Author != store.WikiAgent {
		t.Fatalf("history %+v", hist)
	}
	// A memory revision cannot be read or restored through the wiki.
	if code := e.do("POST", "/api/wiki/revisions/"+strconv.FormatInt(hist[1].ID, 10)+"/revert", nil, nil); code != http.StatusNotFound {
		t.Fatalf("revert memory through the wiki: %d", code)
	}
	e.do("POST", base+"/revisions/"+strconv.FormatInt(hist[1].ID, 10)+"/revert", nil, &page)
	if !strings.Contains(page.Body, "Likes short answers") {
		t.Fatalf("after revert %+v", page)
	}
	res := e.raw("GET", files+"/content?path=owner.md", token, "")
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), "Likes short answers") {
		t.Fatalf("daemon read %q", body)
	}

	// Another computer cannot read Ada's memory.
	_, _ = e.pairAndConnect()
	if res := e.raw("GET", files, e.lastToken, ""); res.StatusCode != http.StatusForbidden {
		t.Fatalf("other computer read: %d", res.StatusCode)
	}

	// Deleting the agent deletes its memory.
	if code := e.do("DELETE", "/api/agents/"+ada.ID, nil, nil); code >= 300 {
		t.Fatalf("delete agent: %d", code)
	}
	if left, _ := e.store.WikiPages(context.Background(), store.AgentScope(ada.ID)); len(left) != 0 {
		t.Fatalf("memory survived its agent: %+v", left)
	}
}
