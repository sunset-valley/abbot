package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func serve(t *testing.T, m *MCP, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := m.Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var res []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var r map[string]any
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("bad line %q", l)
		}
		res = append(res, r)
	}
	return res
}

func TestMCPHandshake(t *testing.T) {
	m := &MCP{AgentID: "agent_00000000000000000000000000000001", Version: "test"}
	res := serve(t, m,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"server/discover"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"browser_screenshot","arguments":{"name":"../x"}}}`,
	)
	if len(res) != 4 {
		t.Fatalf("got %d responses, want 4 (notifications get none)", len(res))
	}
	if v := res[0]["result"].(map[string]any)["protocolVersion"]; v != "2025-11-25" {
		t.Fatalf("protocol version %v, want the client's", v)
	}
	if n := len(res[1]["result"].(map[string]any)["tools"].([]any)); n != len(tools) {
		t.Fatalf("listed %d tools", n)
	}
	if res[2]["error"] == nil {
		t.Fatal("unknown method should be an error")
	}
	if res[3]["result"].(map[string]any)["isError"] != true {
		t.Fatal("tool failure should be a tool error result")
	}
}

func TestMCPOutsideATurnHasNoTools(t *testing.T) {
	res := serve(t, &MCP{}, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if n := len(res[0]["result"].(map[string]any)["tools"].([]any)); n != 0 {
		t.Fatalf("listed %d tools without an agent", n)
	}
}

func TestMCPChecksArgumentsBeforeChrome(t *testing.T) {
	// A relative home would put a profile in the working directory; bad
	// arguments must fail before any Chrome is started.
	m := &MCP{AgentID: "agent_00000000000000000000000000000001", Dir: t.TempDir(), Chrome: Chrome{Home: "relative"}}
	for _, call := range []string{
		`{"name":"browser_click","arguments":{"ref":"x"}}`,
		`{"name":"browser_press_key","arguments":{"key":"F13"}}`,
		`{"name":"browser_nope"}`,
		`{"name":"browser_snapshot"}`,
	} {
		res := serve(t, m, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`+call+`}`)
		if res[0]["result"].(map[string]any)["isError"] != true {
			t.Fatalf("%s should fail", call)
		}
	}
}
