package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/apps/rss"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// EventAppsChanged tells clients apps, feeds or entries changed.
const EventAppsChanged = "apps.changed"

const rssPrefix = "rss_"

var rssTools = []Tool{
	{
		Name:        "rss_feeds",
		Description: "List the owner's RSS feeds (the RSS app): each feed's slug, title and how many entries it has.",
		InputSchema: schema(map[string]any{}),
	},
	{
		Name: "rss_publish",
		Description: "Publish an entry to one of the owner's RSS feeds, which readers such as FreshRSS pull. " +
			"Publishing the same source_id again replaces that entry (its revision goes up, its guid stays), so a retry never makes a duplicate; " +
			"the same content again is reported as unchanged. The summary is markdown (headings, bold, lists, [label](url) links); raw HTML is dropped. " +
			"The result says published, updated or unchanged, with the entry's ID, guid and revision: the entry is live once this returns.",
		InputSchema: schema(map[string]any{
			"feed":         strProp("the feed's slug, from rss_feeds"),
			"source_id":    strProp("your stable ID for this entry, such as x:digest:2026-12-01; at most 200 characters"),
			"title":        strProp("plain-text title, at most 300 characters"),
			"summary":      strProp("the entry's body, in markdown"),
			"url":          strProp("the main link of the entry (http or https), optional"),
			"published_at": strProp("RFC 3339 time, such as 2026-12-01T10:00:00Z; leave out for now"),
		}, "feed", "source_id", "title", "summary"),
	},
	{
		Name:        "rss_entry",
		Description: "Look up an entry of an RSS feed by its source_id, to check whether it was published and see its guid and revision.",
		InputSchema: schema(map[string]any{
			"feed":      strProp("the feed's slug"),
			"source_id": strProp("the entry's source_id"),
		}, "feed", "source_id"),
	},
}

// appTools lists the tools of the apps an agent may use.
func (d *Dispatcher) appTools(ctx context.Context, agentID string) []Tool {
	if ok, err := d.store.AgentHasApp(ctx, store.AppRSS, agentID); err != nil || !ok {
		return nil
	}
	return rssTools
}

func (d *Dispatcher) rssFeed(ctx context.Context, slug string) (store.RSSFeed, error) {
	f, err := d.store.RSSFeedBySlug(ctx, strings.TrimSpace(slug))
	if errors.Is(err, store.ErrNotFound) {
		return f, fmt.Errorf("no feed %q; rss_feeds lists them, and the owner adds feeds in Apps", slug)
	}
	return f, err
}

func (d *Dispatcher) rssTool(ctx context.Context, agent store.Agent, name string, args json.RawMessage) (string, error) {
	switch name {
	case "rss_feeds":
		feeds, err := d.store.RSSFeeds(ctx)
		if err != nil {
			return "", err
		}
		if len(feeds) == 0 {
			return "There are no feeds yet; the owner adds them in Apps → RSS.", nil
		}
		var b strings.Builder
		for _, f := range feeds {
			fmt.Fprintf(&b, "- %s: %s (%d entries)\n", f.Slug, f.Title, f.Entries)
		}
		return b.String(), nil
	case "rss_publish":
		var a struct {
			Feed        string `json:"feed"`
			SourceID    string `json:"source_id"`
			Title       string `json:"title"`
			Summary     string `json:"summary"`
			URL         string `json:"url"`
			PublishedAt string `json:"published_at"`
		}
		if json.Unmarshal(args, &a) != nil {
			return "", errors.New("invalid arguments")
		}
		f, err := d.rssFeed(ctx, a.Feed)
		if err != nil {
			return "", err
		}
		e, err := rss.Entry{SourceID: a.SourceID, Title: a.Title, Summary: a.Summary, URL: a.URL, PublishedAt: a.PublishedAt}.Check(f.ID, agent.ID, time.Now())
		if err != nil {
			return "", err
		}
		got, status, err := d.store.PublishRSSEntry(ctx, e)
		if err != nil {
			return "", err
		}
		if status != store.PublishUnchanged {
			d.hub.Publish(hub.Event{Type: EventAppsChanged, Data: map[string]string{"app": store.AppRSS}})
		}
		return rssResult(status, f, got), nil
	case "rss_entry":
		var a struct {
			Feed     string `json:"feed"`
			SourceID string `json:"source_id"`
		}
		if json.Unmarshal(args, &a) != nil {
			return "", errors.New("invalid arguments")
		}
		f, err := d.rssFeed(ctx, a.Feed)
		if err != nil {
			return "", err
		}
		e, err := d.store.RSSEntryBySource(ctx, f.ID, strings.TrimSpace(a.SourceID))
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Sprintf(`{"status":"not_found","feed":%q,"source_id":%q}`, f.Slug, a.SourceID), nil
		}
		if err != nil {
			return "", err
		}
		return rssResult("found", f, e), nil
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func rssResult(status string, f store.RSSFeed, e store.RSSEntry) string {
	out, _ := json.Marshal(map[string]any{
		"status": status, "feed": f.Slug, "entry_id": e.ID, "guid": e.GUID, "source_id": e.SourceID,
		"revision": e.Revision, "title": e.Title, "published_at": e.PublishedAt.Format(time.RFC3339),
	})
	return string(out)
}
