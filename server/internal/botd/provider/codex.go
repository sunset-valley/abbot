package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// Codex runs the Codex CLI with `codex exec --json`.
type Codex struct {
	// ExtraArgs are appended to every run (for example MCP config overrides).
	ExtraArgs []string
}

// Name implements Provider.
func (Codex) Name() string { return "codex" }

// Detect implements Provider. Models come from Codex's own catalog, keeping
// those it lists in its picker.
func (Codex) Detect(ctx context.Context) protocol.ProviderStatus {
	st := protocol.ProviderStatus{Name: "codex", Models: []protocol.Model{}}
	bin, err := lookPath("codex")
	if err != nil {
		return st
	}
	st.Installed = true
	if out, err := runOutput(ctx, 10*time.Second, bin, "--version"); err == nil {
		f := strings.Fields(out)
		if len(f) > 0 {
			st.Version = f[len(f)-1]
		}
	}
	if _, err := runOutput(ctx, 15*time.Second, bin, "login", "status"); err == nil {
		st.LoggedIn = true
	} else {
		st.Error = "not signed in; run `codex login` on this computer"
	}
	if out, err := runOutput(ctx, 30*time.Second, bin, "debug", "models"); err == nil {
		st.Models = parseCodexModels(out)
	}
	return st
}

func parseCodexModels(out string) []protocol.Model {
	var catalog struct {
		Models []struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Visibility  string `json:"visibility"`
		} `json:"models"`
	}
	models := []protocol.Model{}
	if json.Unmarshal([]byte(out), &catalog) != nil {
		return models
	}
	for _, m := range catalog.Models {
		if m.Visibility == "list" && m.Slug != "" {
			models = append(models, protocol.Model{ID: m.Slug, Label: m.DisplayName})
		}
	}
	return models
}

// codexMCPArgs registers the turn's MCP servers for this run with config
// overrides. JSON strings and arrays of strings are valid TOML values.
func codexMCPArgs(req Request) []string {
	var out []string
	for _, s := range mcpServers(req) {
		cmd, _ := json.Marshal(s.Server.Command)
		args, _ := json.Marshal(s.Server.Args)
		key := "mcp_servers." + s.Name
		out = append(out, "-c", key+".command="+string(cmd), "-c", key+".args="+string(args))
	}
	return out
}

// codexWritableArgs adds directories to the workspace-write sandbox.
func codexWritableArgs(dirs []string) []string {
	if len(dirs) == 0 {
		return nil
	}
	roots, _ := json.Marshal(dirs)
	return []string{"-c", "sandbox_workspace_write.writable_roots=" + string(roots)}
}

// Run implements Provider. Codex has no way to turn its shell off; the
// workspace-write sandbox keeps its commands to the room folder.
func (c Codex) Run(ctx context.Context, req Request, emit func(Event)) (Result, error) {
	bin, err := lookPath("codex")
	if err != nil {
		return Result{}, errors.New("codex is not installed on this computer")
	}
	args := []string{"exec"}
	if req.Session != "" {
		args = append(args, "resume")
	}
	args = append(args, "--json", "--skip-git-repo-check", "-c", `sandbox_mode="workspace-write"`)
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "-c", `model_reasoning_effort="`+req.Effort+`"`)
	}
	// ExtraDirs are not passed: --add-dir would make them writable, and the
	// workspace-write sandbox already lets Codex read anywhere. WritableDirs
	// go in as sandbox writable roots, a config key, since `codex exec
	// resume` has no --add-dir.
	args = append(args, codexWritableArgs(req.WritableDirs)...)
	args = append(args, codexMCPArgs(req)...)
	args = append(args, c.ExtraArgs...)
	if req.Session != "" {
		args = append(args, req.Session)
	}
	args = append(args, req.Prompt)
	return runStreaming(ctx, bin, args, req, "codex", func(r io.Reader) (*Result, error) {
		return parseCodexStream(r, emit)
	})
}

type codexItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
	Tool string `json:"tool"`
}

type codexLine struct {
	Type     string          `json:"type"`
	ThreadID string          `json:"thread_id"`
	Message  string          `json:"message"`
	Item     *codexItem      `json:"item"`
	Usage    json.RawMessage `json:"usage"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func codexToolName(it *codexItem) string {
	switch it.Type {
	case "command_execution":
		return "shell"
	case "file_change":
		return "edit"
	case "web_search":
		return "web_search"
	case "mcp_tool_call":
		if it.Tool != "" {
			return it.Tool
		}
		return "mcp"
	}
	return ""
}

func parseCodexStream(r io.Reader, emit func(Event)) (*Result, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	var session, last string
	for sc.Scan() {
		var line codexLine
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		switch line.Type {
		case "thread.started":
			if line.ThreadID != "" && session == "" {
				session = line.ThreadID
				emit(Event{Session: session})
			}
		case "item.started":
			if line.Item != nil {
				if name := codexToolName(line.Item); name != "" {
					emit(Event{Tool: &Tool{Name: name, State: "start"}})
				}
			}
		case "item.completed":
			if line.Item == nil {
				continue
			}
			if line.Item.Type == "agent_message" && line.Item.Text != "" {
				// Codex sends whole messages; separate consecutive ones.
				if last != "" {
					emit(Event{Text: "\n\n"})
				}
				emit(Event{Text: line.Item.Text})
				last = line.Item.Text
			} else if name := codexToolName(line.Item); name != "" {
				emit(Event{Tool: &Tool{Name: name, State: "done"}})
			}
		case "turn.failed":
			msg := "turn failed"
			if line.Error != nil && line.Error.Message != "" {
				msg = line.Error.Message
			}
			return nil, errors.New("codex: " + msg)
		case "turn.completed":
			return &Result{Session: session, Text: last, Usage: line.Usage}, nil
		}
	}
	return nil, sc.Err()
}
