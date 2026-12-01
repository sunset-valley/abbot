// Package rss is the RSS app: it checks what agents publish and renders
// feeds as RSS 2.0 for readers such as FreshRSS.
package rss

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/sunset-valley/abbot/server/internal/store"
)

// Limits on what agents publish.
const (
	MaxTitle    = 300
	MaxSummary  = 100_000
	MaxSourceID = 200
	MaxURL      = 2000
	// FeedItems is how many entries a feed serves.
	FeedItems = 50
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// ValidSlug reports a feed slug: lowercase letters, digits and hyphens.
func ValidSlug(s string) bool { return slugRe.MatchString(s) }

// NewToken makes a feed token.
func NewToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// TokenOK compares a request's token with the app's. An empty token never
// matches, so feeds are never public.
func TokenOK(got, want string) bool {
	if got == "" || want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// Entry is what an agent publishes.
type Entry struct {
	SourceID    string
	Title       string
	Summary     string
	URL         string
	PublishedAt string // RFC 3339; empty for now
}

// Check validates an entry and returns it as a store entry for the feed.
func (e Entry) Check(feedID, agentID string, now time.Time) (store.RSSEntry, error) {
	out := store.RSSEntry{
		FeedID: feedID, AgentID: agentID,
		SourceID: strings.TrimSpace(e.SourceID), Title: strings.TrimSpace(e.Title),
		Summary: strings.TrimSpace(e.Summary), URL: strings.TrimSpace(e.URL),
	}
	switch {
	case out.SourceID == "" || utf8.RuneCountInString(out.SourceID) > MaxSourceID:
		return out, fmt.Errorf("source_id must be 1 to %d characters", MaxSourceID)
	case out.Title == "" || utf8.RuneCountInString(out.Title) > MaxTitle:
		return out, fmt.Errorf("title must be 1 to %d characters", MaxTitle)
	case out.Summary == "" || len(out.Summary) > MaxSummary:
		return out, fmt.Errorf("summary must be 1 to %d bytes", MaxSummary)
	case len(out.URL) > MaxURL:
		return out, fmt.Errorf("url must be at most %d characters", MaxURL)
	}
	if out.URL != "" {
		u, err := url.Parse(out.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return out, errors.New("url must be an http or https address")
		}
	}
	out.PublishedAt = now.UTC().Truncate(time.Second)
	if p := strings.TrimSpace(e.PublishedAt); p != "" {
		t, err := time.Parse(time.RFC3339, p)
		if err != nil {
			return out, errors.New("published_at must be RFC 3339, such as 2026-12-01T10:00:00Z")
		}
		out.PublishedAt = t.UTC()
	}
	return out, nil
}

// md renders markdown without passing raw HTML through: summaries are
// written from outside content.
var md = goldmark.New(goldmark.WithExtensions(extension.GFM))

// HTML renders a markdown summary as HTML.
func HTML(summary string) string {
	var b bytes.Buffer
	if err := md.Convert([]byte(summary), &b); err != nil {
		return "<pre>" + xmlEscape(summary) + "</pre>"
	}
	return b.String()
}

func xmlEscape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	LastBuild   string    `xml:"lastBuildDate,omitempty"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string  `xml:"title"`
	Link        string  `xml:"link,omitempty"`
	GUID        rssGUID `xml:"guid"`
	PubDate     string  `xml:"pubDate"`
	Description cdata   `xml:"description"`
}

type rssGUID struct {
	Value     string `xml:",chardata"`
	PermaLink bool   `xml:"isPermaLink,attr"`
}

type cdata struct {
	Text string `xml:",cdata"`
}

// Render writes a feed and its entries (newest first) as RSS 2.0. link is
// the channel's web address.
func Render(feed store.RSSFeed, entries []store.RSSEntry, link string) ([]byte, error) {
	desc := feed.Description
	if desc == "" {
		desc = feed.Title
	}
	ch := rssChannel{Title: feed.Title, Link: link, Description: desc}
	if len(entries) > 0 {
		ch.LastBuild = entries[0].UpdatedAt.UTC().Format(time.RFC1123Z)
	}
	for _, e := range entries {
		ch.Items = append(ch.Items, rssItem{
			Title:       e.Title,
			Link:        e.URL,
			GUID:        rssGUID{Value: "abbot:" + feed.Slug + ":" + e.GUID},
			PubDate:     e.PublishedAt.UTC().Format(time.RFC1123Z),
			Description: cdata{HTML(e.Summary)}, // encoding/xml splits any "]]>"
		})
	}
	out, err := xml.MarshalIndent(rssDoc{Version: "2.0", Channel: ch}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}
