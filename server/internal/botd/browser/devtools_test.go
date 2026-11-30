package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestServeEmpty(t *testing.T) {
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"new_page"}}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := serveEmpty(strings.NewReader(in), &out, "test"); err != nil {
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
	if len(res) != 3 {
		t.Fatalf("got %d responses, want 3 (notifications get none)", len(res))
	}
	if v := res[0]["result"].(map[string]any)["protocolVersion"]; v != "2025-11-25" {
		t.Fatalf("protocol version %v, want the client's", v)
	}
	if n := len(res[1]["result"].(map[string]any)["tools"].([]any)); n != 0 {
		t.Fatalf("listed %d tools", n)
	}
	if res[2]["error"] == nil {
		t.Fatal("calling a tool should fail")
	}
}

func TestNodeSupported(t *testing.T) {
	for v, want := range map[string]bool{
		"v20.18.0": false, "v20.19.0": true, "v21.7.0": false, "v22.11.0": false,
		"v22.12.0": true, "v23.0.0": true, "v26.12.1": true, "v18.20.0": false, "junk": false,
	} {
		if got := nodeSupported(v); got != want {
			t.Errorf("nodeSupported(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestDevToolsArgs(t *testing.T) {
	args := DevToolsArgs("http://127.0.0.1:9222", "/rooms/r/a")
	for _, want := range []string{"--browser-url", "http://127.0.0.1:9222", "--filesystem-root", "/rooms/r/a", "--background-new-pages", "--no-usage-statistics", "--no-category-memory"} {
		if !slices.Contains(args, want) {
			t.Errorf("args lack %q: %v", want, args)
		}
	}
}

func TestFindDevTools(t *testing.T) {
	dir := t.TempDir()
	write := func(name, script string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	t.Setenv(EnvDevTools, filepath.Join(dir, "chrome-devtools-mcp"))
	write("chrome-devtools-mcp", "exit 0")
	write("node", "echo v20.18.1")
	if _, err := FindDevTools(context.Background()); err == nil || !strings.Contains(err.Error(), "too old") {
		t.Fatalf("old Node: %v", err)
	}
	write("node", "echo v22.12.0")
	dt, err := FindDevTools(context.Background())
	if err != nil || dt.Node != filepath.Join(dir, "node") {
		t.Fatalf("got %+v, %v", dt, err)
	}
}

func TestPickFront(t *testing.T) {
	pages := []pageInfo{
		{ID: "1", Type: "page", URL: "about:blank"},
		{ID: "2", Type: "service_worker", URL: "https://a.example/sw.js"},
		{ID: "3", Type: "page", URL: "chrome://newtab/"},
		{ID: "4", Type: "page", URL: "https://b.example/"},
		{ID: "5", Type: "page", URL: "https://c.example/"},
	}
	if p, ok := pickFront(pages); !ok || p.ID != "4" {
		t.Fatalf("picked %+v", p)
	}
	if _, ok := pickFront(pages[:3]); ok {
		t.Fatal("no web page should pick none")
	}
}

func TestWithPath(t *testing.T) {
	env := withPath([]string{"HOME=/h", "PATH=/usr/bin:/bin", "PATH=/second"}, "/opt/node/bin")
	var paths []string
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			paths = append(paths, kv)
		}
	}
	if len(paths) != 1 || paths[0] != "PATH=/opt/node/bin:/usr/bin:/bin" {
		t.Fatalf("PATH entries %v", paths)
	}
	if env[0] != "HOME=/h" {
		t.Fatalf("lost other variables: %v", env)
	}
}
