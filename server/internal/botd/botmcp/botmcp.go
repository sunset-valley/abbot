// Package botmcp is botd's "bot" MCP server: the tools an agent uses on its
// conversation (room notes, tasks, routines). It is a thin stdio proxy: the
// server decides which tools a turn gets and runs every call, and accepts
// them only for a turn running on this computer.
package botmcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ServerName is the MCP server name providers register, so its tools are
// mcp__bot__room_note and so on.
const ServerName = "bot"

// EnvTurn carries the turn ID to agy, whose MCP config is global.
const EnvTurn = "BOT_TURN_ID"

// Server serves one turn's bot tools over stdio.
type Server struct {
	ServerURL string
	Token     string
	TurnID    string // empty outside a bot turn: no tools then
	Version   string
	HTTP      *http.Client
}

type rpcRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve answers requests from r until it closes.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	enc := json.NewEncoder(w)
	for sc.Scan() {
		var req rpcRequest
		if json.Unmarshal(sc.Bytes(), &req) != nil || len(req.ID) == 0 || string(req.ID) == "null" {
			continue // notifications need no answer
		}
		result, rpcErr := s.handle(ctx, req)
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

func textResult(text string, isErr bool) map[string]any {
	out := map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}
	if isErr {
		out["isError"] = true
	}
	return out
}

func (s *Server) handle(ctx context.Context, req rpcRequest) (any, *rpcError) {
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
			"serverInfo":      map[string]any{"name": ServerName, "version": s.Version},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		if s.TurnID == "" {
			return map[string]any{"tools": []any{}}, nil
		}
		var out struct {
			Tools []json.RawMessage `json:"tools"`
		}
		if err := s.call(ctx, http.MethodGet, "", nil, &out); err != nil {
			// A turn that ended or a server that cannot be reached offers
			// nothing rather than failing the CLI's startup.
			return map[string]any{"tools": []any{}}, nil
		}
		if out.Tools == nil {
			out.Tools = []json.RawMessage{}
		}
		return map[string]any{"tools": out.Tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil || p.Name == "" {
			return nil, &rpcError{-32602, "invalid params"}
		}
		if s.TurnID == "" {
			return textResult("Error: the bot tools are only available inside a bot turn", true), nil
		}
		if len(p.Arguments) == 0 {
			p.Arguments = json.RawMessage("{}")
		}
		var out struct {
			Text  string `json:"text"`
			Error string `json:"error"`
		}
		if err := s.call(ctx, http.MethodPost, "/"+url.PathEscape(p.Name), p.Arguments, &out); err != nil {
			return textResult("Error: "+err.Error(), true), nil
		}
		if out.Error != "" {
			return textResult("Error: "+out.Error, true), nil
		}
		return textResult(out.Text, false), nil
	}
	return nil, &rpcError{-32601, "method not found"}
}

// call sends one request to the server's tool API for this turn.
func (s *Server) call(ctx context.Context, method, suffix string, body []byte, out any) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	u := strings.TrimRight(s.ServerURL, "/") + "/api/daemon/turns/" + url.PathEscape(s.TurnID) + "/tools" + suffix
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	req.Header.Set("Content-Type", "application/json")
	hc := s.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&e)
		if e.Error.Message == "" {
			e.Error.Message = res.Status
		}
		return fmt.Errorf("%s", e.Error.Message)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
