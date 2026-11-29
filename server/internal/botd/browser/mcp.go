package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ServerName is the MCP server name every provider sees, so its tools are
// mcp__bot-browser__browser_navigate and so on.
const ServerName = "bot-browser"

// Environment botd sets on agy, whose global MCP config cannot carry
// per-turn arguments; the MCP server inherits it.
const (
	EnvAgent = "BOT_AGENT_ID"
	EnvDir   = "BOT_ROOM_DIR"
	EnvHome  = "BOTD_HOME"
)

// MCP serves the browser tools to a provider CLI over stdio (newline-delimited
// JSON-RPC, the MCP stdio transport). The CLI starts one per turn.
type MCP struct {
	Chrome  Chrome
	AgentID string // empty when started outside a bot turn: no tools then
	Dir     string // the room's working directory, for screenshots
	Version string
}

type rpcRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func schema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

var tools = []tool{
	{"browser_navigate", "Open a URL in your own browser window and return a snapshot of the page. The browser shares the owner's signed-in sessions.",
		schema(map[string]any{"url": str("http or https URL")}, "url")},
	{"browser_snapshot", "Return the current page: its interactive elements, numbered as refs for the other tools, and its visible text.",
		schema(map[string]any{})},
	{"browser_click", "Click an element by its ref from the latest snapshot.",
		schema(map[string]any{"ref": str("element number from browser_snapshot")}, "ref")},
	{"browser_type", "Type text into an input, textarea or editable element by ref. Replaces the current value unless append is true.",
		schema(map[string]any{
			"ref":    str("element number from browser_snapshot"),
			"text":   str("text to type"),
			"submit": map[string]any{"type": "boolean", "description": "press Enter afterwards"},
			"append": map[string]any{"type": "boolean", "description": "keep the current value and add to it"},
		}, "ref", "text")},
	{"browser_press_key", "Press a key in the focused element.",
		schema(map[string]any{"key": map[string]any{"type": "string", "enum": KeyNames()}}, "key")},
	{"browser_scroll", "Scroll the page down or up by most of a screen.",
		schema(map[string]any{"direction": map[string]any{"type": "string", "enum": []string{"down", "up"}}}, "direction")},
	{"browser_back", "Go back to the previous page.", schema(map[string]any{})},
	{"browser_screenshot", "Save a screenshot of the visible page as a PNG in the room's shared files (under screenshots/) and return its path, so the owner can see it.",
		schema(map[string]any{"name": str("optional file name without extension, letters, digits, - and _")})},
}

// Serve answers requests from r until it closes.
func (m *MCP) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	enc := json.NewEncoder(w)
	for sc.Scan() {
		var req rpcRequest
		if json.Unmarshal(sc.Bytes(), &req) != nil || len(req.ID) == 0 || string(req.ID) == "null" {
			continue // notifications need no answer
		}
		result, rpcErr := m.handle(ctx, req)
		resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		if rpcErr != nil {
			resp["error"] = rpcErr
		} else {
			resp["result"] = result
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (m *MCP) handle(ctx context.Context, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		return map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "bot-browser", "version": m.Version},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		if m.AgentID == "" {
			return map[string]any{"tools": []tool{}}, nil
		}
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		text, err := m.call(ctx, p.Name, p.Arguments)
		if err != nil {
			return map[string]any{"content": []map[string]any{{"type": "text", "text": "Error: " + err.Error()}}, "isError": true}, nil
		}
		return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}, nil
	}
	return nil, &rpcError{-32601, "method not found"}
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,60}$`)

func (m *MCP) call(ctx context.Context, name string, raw json.RawMessage) (string, error) {
	if m.AgentID == "" {
		return "", fmt.Errorf("the browser is only available inside a bot turn")
	}
	var a struct {
		URL       string `json:"url"`
		Ref       any    `json:"ref"`
		Text      string `json:"text"`
		Submit    bool   `json:"submit"`
		Append    bool   `json:"append"`
		Key       string `json:"key"`
		Direction string `json:"direction"`
		Name      string `json:"name"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &a) != nil {
		return "", fmt.Errorf("invalid arguments")
	}
	ref := strings.Trim(fmt.Sprint(a.Ref), `"[] `)
	if a.Ref == nil {
		ref = ""
	}
	// Check arguments before touching Chrome.
	file := a.Name
	switch name {
	case "browser_navigate", "browser_snapshot", "browser_scroll", "browser_back":
	case "browser_click", "browser_type":
		if !regexp.MustCompile(`^\d+$`).MatchString(ref) {
			return "", fmt.Errorf("ref must be a number from browser_snapshot")
		}
	case "browser_press_key":
		if _, ok := keys[a.Key]; !ok {
			return "", fmt.Errorf("unknown key %q; use one of %s", a.Key, strings.Join(KeyNames(), ", "))
		}
	case "browser_screenshot":
		if m.Dir == "" {
			return "", fmt.Errorf("no room folder for screenshots")
		}
		if file == "" {
			file = time.Now().Format("2006-01-02-150405")
		}
		if !safeName.MatchString(file) {
			return "", fmt.Errorf("name may only use letters, digits, - and _")
		}
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
	if !filepath.IsAbs(m.Chrome.Home) {
		return "", fmt.Errorf("botd home must be an absolute path")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	p, err := OpenPage(ctx, m.Chrome, m.AgentID, true)
	if err != nil {
		return "", err
	}
	defer p.Close()

	where := func() string {
		i := p.Info(ctx)
		return fmt.Sprintf("Now on: %s (%s)", i.Title, i.URL)
	}
	switch name {
	case "browser_navigate":
		if err := p.Navigate(ctx, a.URL); err != nil {
			return "", err
		}
		s, err := p.Snapshot(ctx)
		if err != nil {
			return "", err
		}
		return s.Format(), nil
	case "browser_snapshot":
		s, err := p.Snapshot(ctx)
		if err != nil {
			return "", err
		}
		return s.Format(), nil
	case "browser_click":
		if err := p.Click(ctx, ref); err != nil {
			return "", err
		}
		return "Clicked. " + where(), nil
	case "browser_type":
		if err := p.Type(ctx, ref, a.Text, a.Submit, a.Append); err != nil {
			return "", err
		}
		return "Typed. " + where(), nil
	case "browser_press_key":
		if err := p.Press(ctx, a.Key); err != nil {
			return "", err
		}
		return "Pressed " + a.Key + ". " + where(), nil
	case "browser_scroll":
		if err := p.Scroll(ctx, a.Direction != "up"); err != nil {
			return "", err
		}
		return "Scrolled " + a.Direction + ". Take a snapshot to see the page.", nil
	case "browser_back":
		if err := p.Back(ctx); err != nil {
			return "", err
		}
		return "Went back. " + where(), nil
	case "browser_screenshot":
		png, err := p.Screenshot(ctx, false)
		if err != nil {
			return "", err
		}
		rel := "screenshots/" + file + ".png"
		if err := os.MkdirAll(filepath.Join(m.Dir, "screenshots"), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(m.Dir, filepath.FromSlash(rel)), png, 0o644); err != nil {
			return "", err
		}
		return "Saved " + rel + " in the room files. Link it as [" + file + "](" + rel + ").", nil
	}
	return "", fmt.Errorf("unknown tool %q", name)
}
