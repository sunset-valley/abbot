package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/sunset-valley/abbot/server/internal/gmail"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// oauthStateTTL is how long the owner has to finish Google's consent screen.
const oauthStateTTL = 10 * time.Minute

// gmailSettingsPath is the web page OAuth comes back to.
const gmailSettingsPath = "/settings/gmail"

// oauthStates holds the one-time state values of OAuth flows in progress.
type oauthStates struct {
	mu sync.Mutex
	m  map[string]time.Time
}

func (o *oauthStates) add() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m == nil {
		o.m = map[string]time.Time{}
	}
	now := time.Now()
	for k, exp := range o.m {
		if now.After(exp) {
			delete(o.m, k)
		}
	}
	s := newToken()
	o.m[s] = now.Add(oauthStateTTL)
	return s
}

// take reports whether s is a live state, and uses it up.
func (o *oauthStates) take(s string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	exp, ok := o.m[s]
	delete(o.m, s)
	return ok && s != "" && time.Now().Before(exp)
}

func (s *server) registerConnectionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/connections", s.owner(s.listConnections))
	mux.HandleFunc("GET /api/connections/gmail/start", s.owner(s.gmailStart))
	mux.HandleFunc("GET /api/connections/gmail/callback", s.owner(s.gmailCallback))
	mux.HandleFunc("PUT /api/connections/{id}/agents", s.owner(s.setConnectionAgents))
	mux.HandleFunc("DELETE /api/connections/{id}", s.owner(s.deleteConnection))
}

func (s *server) gmailRedirectURI() string {
	return s.PublicURL + "/api/connections/gmail/callback"
}

func (s *server) listConnections(w http.ResponseWriter, r *http.Request) {
	conns, err := s.Store.Connections(r.Context())
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	out := map[string]any{"google_configured": s.Gmail != nil, "connections": conns}
	if s.Gmail != nil {
		out["redirect_uri"] = s.gmailRedirectURI()
	}
	writeJSON(w, http.StatusOK, out)
}

// gmailStart sends the owner's browser to Google's consent screen.
func (s *server) gmailStart(w http.ResponseWriter, r *http.Request) {
	if s.Gmail == nil {
		writeError(w, http.StatusNotFound, "GOOGLE_NOT_CONFIGURED", "set BOT_GOOGLE_CLIENT_ID, BOT_GOOGLE_CLIENT_SECRET and BOT_PUBLIC_URL to connect Gmail")
		return
	}
	http.Redirect(w, r, s.Gmail.AuthCodeURL(s.states.add(), s.gmailRedirectURI(), r.URL.Query().Get("account")), http.StatusFound)
}

// gmailCallback finishes the OAuth flow and returns to the Gmail settings
// page, with ?connected=<email> or ?error=<message>.
func (s *server) gmailCallback(w http.ResponseWriter, r *http.Request) {
	back := func(key, value string) {
		http.Redirect(w, r, gmailSettingsPath+"?"+url.Values{key: {value}}.Encode(), http.StatusFound)
	}
	q := r.URL.Query()
	if !s.states.take(q.Get("state")) {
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
	if s.Gmail == nil || q.Get("code") == "" {
		back("error", "Google sent no authorization code.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	conn, err := s.connectGmail(ctx, q.Get("code"))
	if err != nil {
		s.Logger.Warn("connection.gmail_failed", "error", err)
		back("error", err.Error())
		return
	}
	s.Logger.Info("connection.gmail_connected", "connection", conn.ID)
	back("connected", conn.Account)
}

var errNoRefreshToken = errors.New("google returned no refresh token; remove the app's access at myaccount.google.com/permissions and connect again")

func (s *server) connectGmail(ctx context.Context, code string) (store.Connection, error) {
	tok, err := s.Gmail.Exchange(ctx, code, s.gmailRedirectURI())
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
// token; a failed revoke still forgets it.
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
	if err := s.Store.DeleteConnection(r.Context(), c.ID); err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	if s.Gmail != nil && c.Kind == store.ConnGmail {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := s.Gmail.Revoke(ctx, c.RefreshToken); err != nil {
			s.Logger.Warn("connection.revoke_failed", "connection", c.ID, "error", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
