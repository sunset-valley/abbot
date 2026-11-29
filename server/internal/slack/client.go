// Package slack bridges rooms to Slack over Socket Mode: the server dials out
// to Slack, so it needs no public webhook URL.
package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is Slack's Web API.
const DefaultBaseURL = "https://slack.com/api/"

// Client calls the Slack Web API.
type Client struct {
	BaseURL  string // ends with a slash; DefaultBaseURL in production
	BotToken string // xoxb-
	AppToken string // xapp-, for Socket Mode
	HTTP     *http.Client
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// APIError is an error Slack reported ({"ok": false, "error": ...}).
type APIError struct {
	Method string
	Code   string
}

func (e *APIError) Error() string { return "slack " + e.Method + ": " + e.Code }

// call posts a form-encoded request, which every method used here accepts.
func (c *Client) call(ctx context.Context, method, token string, params url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+method, strings.NewReader(params.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.http().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return &APIError{Method: method, Code: "ratelimited"}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	var base struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(data, &base); err != nil {
		return fmt.Errorf("slack %s: %s", method, res.Status)
	}
	if !base.OK {
		return &APIError{Method: method, Code: base.Error}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// AuthTest returns the bot's own user ID.
func (c *Client) AuthTest(ctx context.Context) (string, error) {
	var r struct {
		UserID string `json:"user_id"`
	}
	err := c.call(ctx, "auth.test", c.BotToken, url.Values{}, &r)
	return r.UserID, err
}

// OpenConnection returns a Socket Mode WebSocket URL.
func (c *Client) OpenConnection(ctx context.Context) (string, error) {
	var r struct {
		URL string `json:"url"`
	}
	err := c.call(ctx, "apps.connections.open", c.AppToken, url.Values{}, &r)
	return r.URL, err
}

// Post is a message as an author: agents post with their own name, which
// needs the chat:write.customize scope.
type Post struct {
	Channel  string
	Text     string
	Username string
	IconURL  string
}

// PostMessage posts and returns the message ts.
func (c *Client) PostMessage(ctx context.Context, p Post) (string, error) {
	v := url.Values{"channel": {p.Channel}, "text": {p.Text}, "unfurl_links": {"false"}}
	if p.Username != "" {
		v.Set("username", p.Username)
	}
	if p.IconURL != "" {
		v.Set("icon_url", p.IconURL)
	}
	var r struct {
		TS string `json:"ts"`
	}
	err := c.call(ctx, "chat.postMessage", c.BotToken, v, &r)
	return r.TS, err
}

// UpdateMessage replaces a message's text.
func (c *Client) UpdateMessage(ctx context.Context, channel, ts, text string) error {
	return c.call(ctx, "chat.update", c.BotToken, url.Values{"channel": {channel}, "ts": {ts}, "text": {text}}, nil)
}

// PostEphemeral shows a message only to one user.
func (c *Client) PostEphemeral(ctx context.Context, channel, user, text string) error {
	return c.call(ctx, "chat.postEphemeral", c.BotToken, url.Values{"channel": {channel}, "user": {user}, "text": {text}}, nil)
}

// UploadFile shares a file in a channel (the files.uploadV2 flow: get an
// upload URL, send the bytes, complete).
func (c *Client) UploadFile(ctx context.Context, channel, name string, data []byte) error {
	var u struct {
		UploadURL string `json:"upload_url"`
		FileID    string `json:"file_id"`
	}
	err := c.call(ctx, "files.getUploadURLExternal", c.BotToken, url.Values{"filename": {name}, "length": {strconv.Itoa(len(data))}}, &u)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.UploadURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := c.http().Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("slack upload: %s", res.Status)
	}
	files, _ := json.Marshal([]map[string]string{{"id": u.FileID, "title": name}})
	return c.call(ctx, "files.completeUploadExternal", c.BotToken, url.Values{"files": {string(files)}, "channel_id": {channel}}, nil)
}

// Download fetches a private Slack file (url_private_download), up to max
// bytes.
func (c *Client) Download(ctx context.Context, fileURL string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.BotToken)
	res, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errors.New("file is too large")
	}
	return data, nil
}
