// Package mcpremote is a minimal client for a remote MCP server over
// Streamable HTTP, authenticated with a bearer token: enough to list a
// server's tools and call one. Each operation opens its own session.
package mcpremote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrUnauthorized means the server refused the token.
var ErrUnauthorized = errors.New("the server refused the token")

// protocolVersion is the MCP revision the client speaks.
const protocolVersion = "2025-03-26"

// maxResponse bounds one response body.
const maxResponse = 4 << 20

// Client talks to remote MCP servers.
type Client struct {
	HTTP *http.Client
}

// New returns a client with a 30-second timeout per request.
func New() *Client { return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}} }

// Tool is one tool a server offers.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations struct {
		ReadOnlyHint *bool `json:"readOnlyHint"`
	} `json:"annotations"`
}

// ReadOnly reports whether the tool only reads: the server says so, or,
// when it doesn't, its name doesn't start like a change.
func (t Tool) ReadOnly() bool {
	if t.Annotations.ReadOnlyHint != nil {
		return *t.Annotations.ReadOnlyHint
	}
	n := strings.ToLower(t.Name)
	for _, p := range []string{"add", "create", "update", "modify", "edit", "delete", "remove", "set", "move", "import", "write"} {
		if n == p || strings.HasPrefix(n, p+"_") || strings.HasPrefix(n, p+"-") {
			return false
		}
	}
	return true
}

// CheckURL returns the cleaned https (or local http) URL of an MCP endpoint.
func CheckURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("give the server's MCP URL, such as https://example.com/mcp")
	}
	if u.Scheme == "http" && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" {
		return "", errors.New("the MCP URL must use https")
	}
	u.Fragment = ""
	return u.String(), nil
}

type session struct {
	c        *Client
	endpoint string
	token    string
	id       string
	next     int
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *session) rpc(ctx context.Context, method string, params any, out any) error {
	s.next++
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": s.next, "method": method, "params": params})
	if err := s.post(ctx, body, out); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	return nil
}

func (s *session) post(ctx context.Context, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("MCP-Protocol-Version", protocolVersion)
	if s.id != "" {
		req.Header.Set("Mcp-Session-Id", s.id)
	}
	res, err := s.c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return ErrUnauthorized
	}
	if res.StatusCode == http.StatusAccepted || out == nil {
		return nil
	}
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 300)])))
	}
	if id := res.Header.Get("Mcp-Session-Id"); id != "" {
		s.id = id
	}
	msg := lastMessage(raw, res.Header.Get("Content-Type"))
	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if err := json.Unmarshal(msg, &env); err != nil {
		return fmt.Errorf("unreadable response: %w", err)
	}
	if env.Error != nil {
		return fmt.Errorf("server error %d: %s", env.Error.Code, env.Error.Message)
	}
	return json.Unmarshal(env.Result, out)
}

// lastMessage returns the JSON-RPC message of a response: the body, or for
// an event stream its last data event.
func lastMessage(raw []byte, contentType string) []byte {
	text := strings.TrimSpace(string(raw))
	if !strings.Contains(strings.ToLower(contentType), "text/event-stream") && !strings.HasPrefix(text, "event:") && !strings.HasPrefix(text, "data:") {
		return raw
	}
	var last string
	for _, line := range strings.Split(text, "\n") {
		if data, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "data:"); ok && strings.TrimSpace(data) != "" {
			last = strings.TrimSpace(data)
		}
	}
	return []byte(last)
}

func (c *Client) open(ctx context.Context, endpoint, token string) (*session, error) {
	s := &session{c: c, endpoint: endpoint, token: token}
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	err := s.rpc(ctx, "initialize", map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "abbot", "version": "1"},
	}, &init)
	if err != nil {
		return nil, err
	}
	note, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	_ = s.post(ctx, note, nil)
	return s, nil
}

// ListTools returns every tool the server offers.
func (c *Client) ListTools(ctx context.Context, endpoint, token string) ([]Tool, error) {
	s, err := c.open(ctx, endpoint, token)
	if err != nil {
		return nil, err
	}
	var out []Tool
	cursor := ""
	for range 20 {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var page struct {
			Tools      []Tool `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := s.rpc(ctx, "tools/list", params, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Tools...)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	return out, nil
}

// CallTool calls one tool and returns its text content. A result the tool
// marks as an error comes back as an error.
func (c *Client) CallTool(ctx context.Context, endpoint, token, name string, args json.RawMessage) (string, error) {
	s, err := c.open(ctx, endpoint, token)
	if err != nil {
		return "", err
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		IsError           bool            `json:"isError"`
	}
	if err := s.rpc(ctx, "tools/call", map[string]any{"name": name, "arguments": args}, &res); err != nil {
		return "", err
	}
	var parts []string
	for _, c := range res.Content {
		if c.Type == "text" && c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	text := strings.Join(parts, "\n")
	if text == "" && len(res.StructuredContent) > 0 {
		text = string(res.StructuredContent)
	}
	if res.IsError {
		if text == "" {
			text = "the tool failed"
		}
		return "", errors.New(text)
	}
	return text, nil
}
