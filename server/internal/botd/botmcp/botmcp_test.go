package botmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxy(t *testing.T) {
	var gotArgs string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, `{"error":{"message":"bad token"}}`, 401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/daemon/turns/turn_1/tools":
			io.WriteString(w, `{"tools":[{"name":"room_note","description":"d","inputSchema":{"type":"object"}}]}`)
		case "POST /api/daemon/turns/turn_1/tools/room_note":
			b, _ := io.ReadAll(r.Body)
			gotArgs = string(b)
			io.WriteString(w, `{"text":"Saved."}`)
		case "POST /api/daemon/turns/turn_1/tools/bad":
			io.WriteString(w, `{"error":"unknown tool"}`)
		default:
			http.Error(w, `{"error":{"message":"this turn is not running"}}`, 403)
		}
	}))
	defer srv.Close()
	s := &Server{ServerURL: srv.URL, Token: "tok", TurnID: "turn_1"}
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"room_note","arguments":{"text":"We chose Postgres."}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"bad","arguments":{}}}`,
	}, "\n")
	var out bytes.Buffer
	if err := s.Serve(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("responses:\n%s", out.String())
	}
	var list struct {
		Result struct {
			Tools []struct{ Name string } `json:"tools"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(lines[1]), &list)
	if len(list.Result.Tools) != 1 || list.Result.Tools[0].Name != "room_note" {
		t.Fatalf("tools/list %s", lines[1])
	}
	if !strings.Contains(lines[2], `"Saved."`) || strings.Contains(lines[2], "isError") || gotArgs != `{"text":"We chose Postgres."}` {
		t.Fatalf("call %s args %s", lines[2], gotArgs)
	}
	if !strings.Contains(lines[3], `"isError":true`) || !strings.Contains(lines[3], "unknown tool") {
		t.Fatalf("tool error %s", lines[3])
	}

	// Outside a turn: no tools, and a call is refused without asking the server.
	s.TurnID = ""
	out.Reset()
	s.Serve(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), &out)
	if !strings.Contains(out.String(), `"tools":[]`) {
		t.Fatalf("no turn %s", out.String())
	}
}
