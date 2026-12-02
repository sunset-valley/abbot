package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/sunset-valley/abbot/server/internal/apps/rss"
	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// metaRSSToken is the RSS app's feed token.
const metaRSSToken = "rss_token"

// appInfo describes a built-in app.
type appInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Agents      []string `json:"agents"`
}

// apps are the built-in apps, in the order the web app shows them.
var apps = []appInfo{
	{ID: store.AppRSS, Name: "RSS", Description: "Feeds your agents publish to, served at private URLs for readers such as FreshRSS."},
}

func findApp(id string) (appInfo, bool) {
	for _, a := range apps {
		if a.ID == id {
			return a, true
		}
	}
	return appInfo{}, false
}

func (s *server) registerAppRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/apps", s.owner(s.listApps))
	mux.HandleFunc("PUT /api/apps/{app}/agents", s.owner(s.setAppAgents))
	mux.HandleFunc("GET /api/apps/rss", s.owner(s.getRSS))
	mux.HandleFunc("POST /api/apps/rss/token", s.owner(s.newRSSToken))
	mux.HandleFunc("POST /api/apps/rss/feeds", s.owner(s.createFeed))
	mux.HandleFunc("PATCH /api/apps/rss/feeds/{id}", s.owner(s.updateFeed))
	mux.HandleFunc("DELETE /api/apps/rss/feeds/{id}", s.owner(s.deleteFeed))
	mux.HandleFunc("GET /api/apps/rss/feeds/{id}/entries", s.owner(s.feedEntries))
	mux.HandleFunc("DELETE /api/apps/rss/entries/{id}", s.owner(s.deleteEntry))
	mux.HandleFunc("GET /api/apps/mail", s.owner(s.getMailApp))
	mux.HandleFunc("PUT /api/apps/mail", s.owner(s.setMailApp))
	// The feeds themselves: no session, only the token.
	mux.HandleFunc("GET /rss/{file}", s.serveFeed)
}

func (s *server) appsChanged() { s.appChanged(store.AppRSS) }

func (s *server) appChanged(app string) {
	s.Hub.Publish(hub.Event{Type: dispatch.EventAppsChanged, Data: map[string]string{"app": app}})
}

func (s *server) appView(ctx context.Context, a appInfo) (appInfo, error) {
	agents, err := s.Store.AppAgents(ctx, a.ID)
	a.Agents = agents
	return a, err
}

func (s *server) listApps(w http.ResponseWriter, r *http.Request) {
	out := make([]appInfo, 0, len(apps))
	for _, a := range apps {
		v, err := s.appView(r.Context(), a)
		if err != nil {
			writeInternal(w, s.Logger, err)
			return
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": out})
}

func (s *server) setAppAgents(w http.ResponseWriter, r *http.Request) {
	a, ok := findApp(r.PathValue("app"))
	if !ok {
		writeError(w, http.StatusNotFound, "APP_NOT_FOUND", "no such app")
		return
	}
	var req struct {
		AgentIDs []string `json:"agent_ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	err := s.Store.SetAppAgents(r.Context(), a.ID, req.AgentIDs)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusBadRequest, "AGENT_NOT_FOUND", "no such agent")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	v, err := s.appView(r.Context(), a)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.appsChanged()
	writeJSON(w, http.StatusOK, v)
}

// rssToken returns the feed token, making one the first time.
func (s *server) rssToken(ctx context.Context) (string, error) {
	tok, err := s.Store.GetMeta(ctx, metaRSSToken)
	if err != nil || tok != "" {
		return tok, err
	}
	tok = rss.NewToken()
	return tok, s.Store.SetMeta(ctx, metaRSSToken, tok)
}

// baseURL is where the web app is reached: the configured public address,
// or the request's own.
func (s *server) baseURL(r *http.Request) string {
	if s.PublicURL != "" {
		return strings.TrimRight(s.PublicURL, "/")
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

type feedView struct {
	store.RSSFeed
	URL string `json:"url"`
}

func (s *server) feedView(r *http.Request, f store.RSSFeed, tok string) feedView {
	return feedView{RSSFeed: f, URL: s.baseURL(r) + "/rss/" + f.Slug + ".xml?token=" + url.QueryEscape(tok)}
}

func (s *server) getRSS(w http.ResponseWriter, r *http.Request) {
	tok, err := s.rssToken(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	feeds, err := s.Store.RSSFeeds(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	out := make([]feedView, len(feeds))
	for i, f := range feeds {
		out[i] = s.feedView(r, f, tok)
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": tok, "feeds": out})
}

func (s *server) newRSSToken(w http.ResponseWriter, r *http.Request) {
	tok := rss.NewToken()
	if err := s.Store.SetMeta(r.Context(), metaRSSToken, tok); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.appsChanged()
	writeJSON(w, http.StatusOK, map[string]string{"token": tok})
}

const (
	maxFeedTitle = 200
	maxFeedDesc  = 1000
)

func checkFeedText(title, desc string) string {
	switch {
	case title == "" || utf8.RuneCountInString(title) > maxFeedTitle:
		return "a feed needs a title of at most 200 characters"
	case utf8.RuneCountInString(desc) > maxFeedDesc:
		return "the description can be at most 1000 characters"
	}
	return ""
}

func (s *server) createFeed(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug        string `json:"slug"`
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if !decode(w, r, &req) {
		return
	}
	slug, title, desc := strings.TrimSpace(req.Slug), strings.TrimSpace(req.Title), strings.TrimSpace(req.Description)
	if !rss.ValidSlug(slug) {
		writeError(w, http.StatusBadRequest, "INVALID_FEED", "the slug must be lowercase letters, digits and hyphens, at most 63 characters")
		return
	}
	if msg := checkFeedText(title, desc); msg != "" {
		writeError(w, http.StatusBadRequest, "INVALID_FEED", msg)
		return
	}
	f, err := s.Store.CreateRSSFeed(r.Context(), slug, title, desc)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "FEED_EXISTS", "a feed with that slug exists")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	tok, err := s.rssToken(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.appsChanged()
	writeJSON(w, http.StatusCreated, s.feedView(r, f, tok))
}

func (s *server) updateFeed(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
	}
	if !decode(w, r, &req) {
		return
	}
	f, err := s.Store.GetRSSFeed(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "FEED_NOT_FOUND", "no such feed")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	title, desc := f.Title, f.Description
	if req.Title != nil {
		title = strings.TrimSpace(*req.Title)
	}
	if req.Description != nil {
		desc = strings.TrimSpace(*req.Description)
	}
	if msg := checkFeedText(title, desc); msg != "" {
		writeError(w, http.StatusBadRequest, "INVALID_FEED", msg)
		return
	}
	f, err = s.Store.UpdateRSSFeed(r.Context(), f.ID, title, desc)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	tok, err := s.rssToken(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.appsChanged()
	writeJSON(w, http.StatusOK, s.feedView(r, f, tok))
}

func (s *server) deleteFeed(w http.ResponseWriter, r *http.Request) {
	err := s.Store.DeleteRSSFeed(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "FEED_NOT_FOUND", "no such feed")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.appsChanged()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) feedEntries(w http.ResponseWriter, r *http.Request) {
	f, err := s.Store.GetRSSFeed(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "FEED_NOT_FOUND", "no such feed")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	entries, err := s.Store.RSSEntries(r.Context(), f.ID, 100)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *server) deleteEntry(w http.ResponseWriter, r *http.Request) {
	err := s.Store.DeleteRSSEntry(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "ENTRY_NOT_FOUND", "no such entry")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.appsChanged()
	w.WriteHeader(http.StatusNoContent)
}

// serveFeed serves /rss/{slug}.xml?token=…. A missing or wrong token, or an
// unknown feed, is the same 404, so the URL reveals nothing without it.
func (s *server) serveFeed(w http.ResponseWriter, r *http.Request) {
	notFound := func() { http.Error(w, "not found", http.StatusNotFound) }
	slug, ok := strings.CutSuffix(r.PathValue("file"), ".xml")
	if !ok || !rss.ValidSlug(slug) {
		notFound()
		return
	}
	want, err := s.Store.GetMeta(r.Context(), metaRSSToken)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	if !rss.TokenOK(r.URL.Query().Get("token"), want) {
		notFound()
		return
	}
	f, err := s.Store.RSSFeedBySlug(r.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		notFound()
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	entries, err := s.Store.RSSEntries(r.Context(), f.ID, rss.FeedItems)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	body, err := rss.Render(f, entries, s.baseURL(r)+"/apps")
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Write(body)
}
