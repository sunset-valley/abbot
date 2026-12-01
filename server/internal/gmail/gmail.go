// Package gmail talks to Google for the Gmail connection: the OAuth web flow
// that links the owner's account, and the parts of the Gmail API the agents'
// tools use. It holds no state; the caller keeps the tokens.
package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Google's endpoints.
const (
	DefaultAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	DefaultTokenURL = "https://oauth2.googleapis.com/token"
	DefaultAPIURL   = "https://gmail.googleapis.com/gmail/v1/users/me/"
	DefaultRevoke   = "https://oauth2.googleapis.com/revoke"
)

// Scope lets the server read, send, draft and label mail and move it to the
// trash, but not delete it for good.
const Scope = "https://www.googleapis.com/auth/gmail.modify"

// ErrRevoked means Google refused the refresh token: the owner revoked
// access, changed their password, or the token expired (as it does after a
// week while the OAuth consent screen is in testing).
var ErrRevoked = errors.New("google refused the refresh token")

// ErrUnauthorized means the access token was not accepted.
var ErrUnauthorized = errors.New("google did not accept the access token")

// Client calls Google with the server's OAuth client.
type Client struct {
	ClientID     string
	ClientSecret string
	AuthURL      string // DefaultAuthURL in production
	TokenURL     string // DefaultTokenURL
	APIURL       string // DefaultAPIURL; ends with a slash
	RevokeURL    string // DefaultRevoke
	HTTP         *http.Client
}

// New returns a client for Google's production endpoints.
func New(clientID, clientSecret string) *Client {
	return &Client{ClientID: clientID, ClientSecret: clientSecret, AuthURL: DefaultAuthURL, TokenURL: DefaultTokenURL, APIURL: DefaultAPIURL, RevokeURL: DefaultRevoke}
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// Token is what Google's token endpoint returns.
type Token struct {
	AccessToken  string
	RefreshToken string // only from an exchange (and not always then)
	Expiry       time.Time
	Scope        string
}

// HasScope reports whether the granted scopes include s.
func (t Token) HasScope(s string) bool {
	for _, f := range strings.Fields(t.Scope) {
		if f == s {
			return true
		}
	}
	return false
}

// AuthCodeURL is where the owner's browser goes to grant access to scopes
// (Scope, Gmail's, when none are given). The same OAuth client links every
// Google connection. Offline access with a forced consent screen makes
// Google return a refresh token even when the account granted access before.
func (c *Client) AuthCodeURL(state, redirectURI, loginHint string, scopes ...string) string {
	if len(scopes) == 0 {
		scopes = []string{Scope}
	}
	v := url.Values{
		"client_id":              {c.ClientID},
		"redirect_uri":           {redirectURI},
		"response_type":          {"code"},
		"scope":                  {strings.Join(scopes, " ")},
		"access_type":            {"offline"},
		"prompt":                 {"consent"},
		"include_granted_scopes": {"true"},
		"state":                  {state},
	}
	if loginHint != "" {
		v.Set("login_hint", loginHint)
	}
	return c.AuthURL + "?" + v.Encode()
}

// Exchange trades an authorization code for tokens.
func (c *Client) Exchange(ctx context.Context, code, redirectURI string) (Token, error) {
	return c.token(ctx, url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {redirectURI},
	})
}

// Refresh gets a new access token. It returns ErrRevoked when Google refuses
// the refresh token.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (Token, error) {
	return c.token(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	})
}

func (c *Client) token(ctx context.Context, v url.Values) (Token, error) {
	v.Set("client_id", c.ClientID)
	v.Set("client_secret", c.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.TokenURL, strings.NewReader(v.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http().Do(req)
	if err != nil {
		return Token{}, err
	}
	defer res.Body.Close()
	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Scope        string `json:"scope"`
		Error        string `json:"error"`
		Description  string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil {
		return Token{}, fmt.Errorf("google token: %s", res.Status)
	}
	if out.Error == "invalid_grant" {
		return Token{}, ErrRevoked
	}
	if out.Error != "" || out.AccessToken == "" {
		msg := out.Error
		if out.Description != "" {
			msg += ": " + out.Description
		}
		if msg == "" {
			msg = res.Status
		}
		return Token{}, fmt.Errorf("google token: %s", msg)
	}
	t := Token{AccessToken: out.AccessToken, RefreshToken: out.RefreshToken, Scope: out.Scope}
	if out.ExpiresIn > 0 {
		t.Expiry = time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)
	}
	return t, nil
}

// Revoke asks Google to end the access a token grants.
func (c *Client) Revoke(ctx context.Context, token string) error {
	if c.RevokeURL == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.RevokeURL, strings.NewReader(url.Values{"token": {token}}.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http().Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode != http.StatusBadRequest { // 400: already invalid
		return fmt.Errorf("google revoke: %s", res.Status)
	}
	return nil
}

// APIError is an error the Gmail API reported.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("gmail: %s (%d)", e.Message, e.Status) }

// call sends one Gmail API request. A 401 returns ErrUnauthorized so the
// caller can refresh the token and retry.
func (c *Client) call(ctx context.Context, token, method, path string, query url.Values, body, out any) error {
	u := c.APIURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&e)
		if e.Error.Message == "" {
			e.Error.Message = res.Status
		}
		return &APIError{Status: res.StatusCode, Message: e.Error.Message}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out)
}

// Profile returns the account's email address.
func (c *Client) Profile(ctx context.Context, token string) (string, error) {
	var out struct {
		EmailAddress string `json:"emailAddress"`
	}
	if err := c.call(ctx, token, http.MethodGet, "profile", nil, nil, &out); err != nil {
		return "", err
	}
	if out.EmailAddress == "" {
		return "", errors.New("gmail: the profile has no email address")
	}
	return out.EmailAddress, nil
}

// Header is one message header.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Part is a message's MIME tree, as the API returns it.
type Part struct {
	MimeType string   `json:"mimeType"`
	Filename string   `json:"filename"`
	Headers  []Header `json:"headers"`
	Body     struct {
		Size         int    `json:"size"`
		Data         string `json:"data"`
		AttachmentID string `json:"attachmentId"`
	} `json:"body"`
	Parts []Part `json:"parts"`
}

// Header returns the first header with that name, or "".
func (p *Part) Header(name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

// Message is one email.
type Message struct {
	ID           string   `json:"id"`
	ThreadID     string   `json:"threadId"`
	LabelIDs     []string `json:"labelIds"`
	Snippet      string   `json:"snippet"`
	InternalDate string   `json:"internalDate"` // milliseconds since the epoch
	Payload      Part     `json:"payload"`
}

// Time is when Gmail received the message.
func (m *Message) Time() time.Time {
	var ms int64
	fmt.Sscan(m.InternalDate, &ms)
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

// ListResult is one page of message IDs.
type ListResult struct {
	Messages []struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	} `json:"messages"`
	NextPageToken      string `json:"nextPageToken"`
	ResultSizeEstimate int    `json:"resultSizeEstimate"`
}

// List finds messages matching a Gmail search query.
func (c *Client) List(ctx context.Context, token, query string, max int, pageToken string) (ListResult, error) {
	v := url.Values{"maxResults": {fmt.Sprint(max)}}
	if query != "" {
		v.Set("q", query)
	}
	if pageToken != "" {
		v.Set("pageToken", pageToken)
	}
	var out ListResult
	err := c.call(ctx, token, http.MethodGet, "messages", v, nil, &out)
	return out, err
}

// MetadataHeaders are the headers a metadata fetch asks for.
var MetadataHeaders = []string{"From", "To", "Cc", "Subject", "Date", "Message-ID", "References", "Reply-To"}

// Get fetches one message: format "full" for the body, "metadata" for the
// headers in MetadataHeaders only.
func (c *Client) Get(ctx context.Context, token, id, format string) (Message, error) {
	v := url.Values{"format": {format}}
	if format == "metadata" {
		v["metadataHeaders"] = MetadataHeaders
	}
	var out Message
	err := c.call(ctx, token, http.MethodGet, "messages/"+url.PathEscape(id), v, nil, &out)
	return out, err
}

// Thread fetches every message of a thread in full.
func (c *Client) Thread(ctx context.Context, token, id string) ([]Message, error) {
	var out struct {
		Messages []Message `json:"messages"`
	}
	err := c.call(ctx, token, http.MethodGet, "threads/"+url.PathEscape(id), url.Values{"format": {"full"}}, nil, &out)
	return out.Messages, err
}

// Label is a Gmail label.
type Label struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // system or user
}

// Labels lists the account's labels.
func (c *Client) Labels(ctx context.Context, token string) ([]Label, error) {
	var out struct {
		Labels []Label `json:"labels"`
	}
	err := c.call(ctx, token, http.MethodGet, "labels", nil, nil, &out)
	return out.Labels, err
}

// Modify adds and removes labels on messages.
func (c *Client) Modify(ctx context.Context, token string, ids, add, remove []string) error {
	return c.call(ctx, token, http.MethodPost, "messages/batchModify", nil,
		map[string]any{"ids": ids, "addLabelIds": add, "removeLabelIds": remove}, nil)
}

// Trash moves a message to the trash, where Gmail keeps it for 30 days.
func (c *Client) Trash(ctx context.Context, token, id string) error {
	return c.call(ctx, token, http.MethodPost, "messages/"+url.PathEscape(id)+"/trash", nil, struct{}{}, nil)
}

// Send sends a raw RFC 5322 message, in threadID when it is a reply.
func (c *Client) Send(ctx context.Context, token string, raw []byte, threadID string) (Message, error) {
	var out Message
	err := c.call(ctx, token, http.MethodPost, "messages/send", nil, rawMessage(raw, threadID), &out)
	return out, err
}

// Draft saves a raw message as a draft and returns the draft's ID.
func (c *Client) Draft(ctx context.Context, token string, raw []byte, threadID string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.call(ctx, token, http.MethodPost, "drafts", nil, map[string]any{"message": rawMessage(raw, threadID)}, &out)
	return out.ID, err
}

func rawMessage(raw []byte, threadID string) map[string]any {
	m := map[string]any{"raw": base64.URLEncoding.EncodeToString(raw)}
	if threadID != "" {
		m["threadId"] = threadID
	}
	return m
}
