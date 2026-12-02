package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/sunset-valley/abbot/server/internal/gcal"
	"github.com/sunset-valley/abbot/server/internal/gmail"
	"github.com/sunset-valley/abbot/server/internal/mcpremote"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// oauthStateTTL is how long the owner has to finish Google's consent screen.
const oauthStateTTL = 10 * time.Minute

// googleCallbackPath is where Google sends the owner back for every Google
// connection. It keeps its first name so the redirect URI already
// registered for Gmail serves Calendar too; the state says which kind.
const googleCallbackPath = "/api/connections/gmail/callback"

// settingsPaths are the web pages OAuth comes back to, by kind.
var settingsPaths = map[string]string{
	store.ConnGmail:    "/settings/gmail",
	store.ConnCalendar: "/settings/calendar",
}

// oauthState is one OAuth flow in progress: which kind it links and until
// when.
type oauthState struct {
	kind    string
	expires time.Time
}

// oauthStates holds the one-time state values of OAuth flows in progress.
type oauthStates struct {
	mu sync.Mutex
	m  map[string]oauthState
}

func (o *oauthStates) add(kind string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m == nil {
		o.m = map[string]oauthState{}
	}
	now := time.Now()
	for k, st := range o.m {
		if now.After(st.expires) {
			delete(o.m, k)
		}
	}
	s := newToken()
	o.m[s] = oauthState{kind: kind, expires: now.Add(oauthStateTTL)}
	return s
}

// take returns the kind of a live state, and uses it up; "" if s is not one.
func (o *oauthStates) take(s string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	st, ok := o.m[s]
	delete(o.m, s)
	if !ok || s == "" || !time.Now().Before(st.expires) {
		return ""
	}
	return st.kind
}

func (s *server) registerConnectionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/connections", s.owner(s.listConnections))
	mux.HandleFunc("GET /api/connections/gmail/start", s.owner(s.oauthStart(store.ConnGmail)))
	mux.HandleFunc("GET /api/connections/gcal/start", s.owner(s.oauthStart(store.ConnCalendar)))
	mux.HandleFunc("GET "+googleCallbackPath, s.owner(s.googleCallback))
	mux.HandleFunc("POST /api/connections/ezbk", s.owner(s.connectEzbk))
	mux.HandleFunc("PUT /api/connections/{id}/agents", s.owner(s.setConnectionAgents))
	mux.HandleFunc("DELETE /api/connections/{id}", s.owner(s.deleteConnection))
}

func (s *server) googleRedirectURI() string {
	return s.PublicURL + googleCallbackPath
}

// kindEnabled reports whether the server can link connections of a kind.
func (s *server) kindEnabled(kind string) bool {
	switch kind {
	case store.ConnGmail:
		return s.Gmail != nil
	case store.ConnCalendar:
		return s.Gmail != nil && s.Calendar != nil
	}
	return false
}

func (s *server) listConnections(w http.ResponseWriter, r *http.Request) {
	conns, err := s.Store.Connections(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	out := map[string]any{"google_configured": s.Gmail != nil, "calendar_configured": s.kindEnabled(store.ConnCalendar), "connections": conns}
	if s.Gmail != nil {
		out["redirect_uri"] = s.googleRedirectURI()
	}
	writeJSON(w, http.StatusOK, out)
}

// oauthStart sends the owner's browser to Google's consent screen for a
// connection of kind.
func (s *server) oauthStart(kind string) http.HandlerFunc {
	scopes := []string{gmail.Scope}
	if kind == store.ConnCalendar {
		scopes = gcal.Scopes
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.kindEnabled(kind) {
			writeError(w, http.StatusNotFound, "GOOGLE_NOT_CONFIGURED", "set BOT_GOOGLE_CLIENT_ID, BOT_GOOGLE_CLIENT_SECRET and BOT_PUBLIC_URL to connect Google accounts")
			return
		}
		http.Redirect(w, r, s.Gmail.AuthCodeURL(s.states.add(kind), s.googleRedirectURI(), r.URL.Query().Get("account"), scopes...), http.StatusFound)
	}
}

// googleCallback finishes the OAuth flow and returns to the kind's settings
// page, with ?connected=<email> or ?error=<message>.
func (s *server) googleCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := s.states.take(q.Get("state"))
	page := settingsPaths[kind]
	if page == "" {
		page = settingsPaths[store.ConnGmail]
	}
	back := func(key, value string) {
		http.Redirect(w, r, page+"?"+url.Values{key: {value}}.Encode(), http.StatusFound)
	}
	if kind == "" {
		back("error", "The sign-in expired or did not start here. Try again.")
		return
	}
	if e := q.Get("error"); e != "" {
		if e == "access_denied" {
			back("error", "Google access was not granted.")
		} else {
			back("error", "Google said: "+e)
		}
		return
	}
	if !s.kindEnabled(kind) || q.Get("code") == "" {
		back("error", "Google sent no authorization code.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	connect := s.connectGmail
	if kind == store.ConnCalendar {
		connect = s.connectCalendar
	}
	conn, err := connect(ctx, q.Get("code"))
	if err != nil {
		s.Logger.Warn("connection.failed", "kind", kind, "error", err)
		back("error", err.Error())
		return
	}
	s.Logger.Info("connection.connected", "kind", kind, "connection", conn.ID)
	back("connected", conn.Account)
}

var errNoRefreshToken = errors.New("google returned no refresh token; remove the app's access at myaccount.google.com/permissions and connect again")

func (s *server) connectGmail(ctx context.Context, code string) (store.Connection, error) {
	tok, err := s.Gmail.Exchange(ctx, code, s.googleRedirectURI())
	if err != nil {
		return store.Connection{}, err
	}
	if !tok.HasScope(gmail.Scope) {
		return store.Connection{}, errors.New("gmail access was not granted; tick the Gmail box on Google's consent screen")
	}
	if tok.RefreshToken == "" {
		return store.Connection{}, errNoRefreshToken
	}
	email, err := s.Gmail.Profile(ctx, tok.AccessToken)
	if err != nil {
		return store.Connection{}, err
	}
	return s.Store.SaveConnection(ctx, store.Connection{
		Kind: store.ConnGmail, Account: email, RefreshToken: tok.RefreshToken,
		AccessToken: tok.AccessToken, ExpiresAt: tok.Expiry, Scope: tok.Scope,
	})
}

func (s *server) connectCalendar(ctx context.Context, code string) (store.Connection, error) {
	tok, err := s.Gmail.Exchange(ctx, code, s.googleRedirectURI())
	if err != nil {
		return store.Connection{}, err
	}
	for _, sc := range gcal.Scopes {
		if !tok.HasScope(sc) {
			return store.Connection{}, errors.New("calendar access was not granted; tick every Calendar box on Google's consent screen")
		}
	}
	if tok.RefreshToken == "" {
		return store.Connection{}, errNoRefreshToken
	}
	primary, err := s.Calendar.Primary(ctx, tok.AccessToken)
	if err != nil {
		return store.Connection{}, err
	}
	return s.Store.SaveConnection(ctx, store.Connection{
		Kind: store.ConnCalendar, Account: primary.ID, RefreshToken: tok.RefreshToken,
		AccessToken: tok.AccessToken, ExpiresAt: tok.Expiry, Scope: tok.Scope,
	})
}

func (s *server) setConnectionAgents(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Agents []store.ConnectionGrant `json:"agents"`
	}
	if !decode(w, r, &req) {
		return
	}
	seen := map[string]bool{}
	for _, g := range req.Agents {
		if g.Access != store.AccessRead && g.Access != store.AccessWrite {
			writeError(w, http.StatusBadRequest, "INVALID_ACCESS", "access must be read or write")
			return
		}
		if seen[g.AgentID] {
			writeError(w, http.StatusBadRequest, "DUPLICATE_AGENT", "each agent once")
			return
		}
		seen[g.AgentID] = true
		if _, err := s.Store.GetAgent(r.Context(), g.AgentID); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "AGENT_NOT_FOUND", "no such agent")
			return
		} else if err != nil {
			writeInternal(w, s.Logger, err)
			return
		}
	}
	err := s.Store.SetConnectionAgents(r.Context(), r.PathValue("id"), req.Agents)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such connection")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteConnection forgets a connection and asks Google to revoke its
// token; a failed revoke still forgets it. Google ends the whole grant of
// an account to the OAuth client on a revoke, so while another connection
// (Gmail or Calendar) uses the same account, the token is left alone.
func (s *server) deleteConnection(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetConnection(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such connection")
		return
	}
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	shared, err := s.Store.AccountShared(r.Context(), c.ID, c.Account)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	gone, err := s.Store.MailRoomIDs(r.Context(), "", c.ID)
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	if err := s.Store.DeleteConnection(r.Context(), c.ID); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.cascadedRooms(gone) // its mail discussions went with it
	s.Dispatcher.ForgetRemoteTools(c.ID)
	if s.Gmail != nil && !shared && (c.Kind == store.ConnGmail || c.Kind == store.ConnCalendar) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := s.Gmail.Revoke(ctx, c.RefreshToken); err != nil {
			s.Logger.Warn("connection.revoke_failed", "connection", c.ID, "error", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// connectEzbk saves an ezBookkeeping connection, or a new token for the one
// with the same URL, after checking that the server takes the token.
func (s *server) connectEzbk(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if !decode(w, r, &req) {
		return
	}
	endpoint, err := mcpremote.CheckURL(req.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_URL", err.Error())
		return
	}
	token := strings.TrimSpace(req.Token)
	token = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(token, "Bearer "), "bearer "))
	if token == "" || len(token) > 4096 {
		writeError(w, http.StatusBadRequest, "INVALID_TOKEN", "give the token")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if _, err := s.Dispatcher.MCP.ListTools(ctx, endpoint, token); errors.Is(err, mcpremote.ErrUnauthorized) {
		writeError(w, http.StatusBadRequest, "TOKEN_REFUSED", "ezBookkeeping refused the token")
		return
	} else if err != nil {
		writeError(w, http.StatusBadGateway, "SERVER_UNREACHABLE", "couldn't reach the MCP server: "+err.Error())
		return
	}
	c, err := s.Store.SaveConnection(r.Context(), store.Connection{Kind: store.ConnEzbk, Account: endpoint, AccessToken: token})
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	s.Dispatcher.ForgetRemoteTools(c.ID)
	writeJSON(w, http.StatusCreated, c)
}
