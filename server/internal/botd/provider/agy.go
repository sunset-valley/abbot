package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// Agy runs the Antigravity CLI in print mode with stream-json output.
type Agy struct{}

// Name implements Provider.
func (Agy) Name() string { return "agy" }

// Detect implements Provider: version from `agy --version`, login and models
// from `agy models` (which needs a signed-in CLI).
func (Agy) Detect(ctx context.Context) protocol.ProviderStatus {
	st := protocol.ProviderStatus{Name: "agy", Models: []protocol.Model{}}
	bin, err := lookPath("agy")
	if err != nil {
		return st
	}
	st.Installed = true
	if out, err := runOutput(ctx, 10*time.Second, bin, "--version"); err == nil {
		st.Version = strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
	}
	out, err := runOutput(ctx, 30*time.Second, bin, "models")
	if err != nil {
		st.Error = "`agy models` failed; sign in with `agy` on this computer"
		return st
	}
	st.Models = parseAgyModels(out)
	st.LoggedIn = len(st.Models) > 0
	return st
}

// parseAgyModels reads "id<TAB>label" lines, skipping anything else.
func parseAgyModels(out string) []protocol.Model {
	models := []protocol.Model{}
	for _, line := range strings.Split(out, "\n") {
		id, label, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && id != "" {
			models = append(models, protocol.Model{ID: id, Label: strings.TrimSpace(label)})
		}
	}
	return models
}

// agyLine is one stream-json line. Only the fields botd uses are decoded.
type agyLine struct {
	Event          string `json:"event"`
	ConversationID string `json:"conversation_id"`
	StepUpdate     *struct {
		State     string `json:"state"`
		StepType  string `json:"step_type"`
		TextDelta string `json:"text_delta"`
		ToolName  string `json:"tool_name"`
	} `json:"step_update"`
	Result *struct {
		ConversationID string          `json:"conversation_id"`
		Status         string          `json:"status"`
		Response       string          `json:"response"`
		Usage          json.RawMessage `json:"usage"`
	} `json:"result"`
}

// Run implements Provider.
func (a Agy) Run(ctx context.Context, req Request, emit func(Event)) (Result, error) {
	bin, err := lookPath("agy")
	if err != nil {
		return Result{}, fmt.Errorf("agy is not installed on this computer")
	}
	args := []string{"-p", req.Prompt, "--output-format", "stream-json", "--mode", "accept-edits"}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Session != "" {
		args = append(args, "--conversation", req.Session)
	}
	cmd := command(ctx, bin, args, req.Dir)
	stderr := &tailBuffer{n: 4096}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	res, parseErr := parseAgyStream(stdout, emit)
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return Result{}, ErrCancelled
	}
	if parseErr != nil {
		return Result{}, parseErr
	}
	if res == nil {
		msg := stderr.String()
		if msg == "" && waitErr != nil {
			msg = waitErr.Error()
		}
		return Result{}, fmt.Errorf("agy exited without a result: %s", msg)
	}
	return *res, nil
}

// parseAgyStream turns stream-json lines into events and returns the final
// result, or nil if the stream ended without one.
func parseAgyStream(r io.Reader, emit func(Event)) (*Result, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	sessionSent := false
	for sc.Scan() {
		var line agyLine
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		switch line.Event {
		case "init":
			if line.ConversationID != "" && !sessionSent {
				sessionSent = true
				emit(Event{Session: line.ConversationID})
			}
		case "step_update":
			s := line.StepUpdate
			if s == nil {
				continue
			}
			switch s.StepType {
			case "agent_response":
				if s.TextDelta != "" {
					emit(Event{Text: s.TextDelta})
				}
			case "tool":
				state := "start"
				if s.State == "DONE" {
					state = "done"
				}
				emit(Event{Tool: &Tool{Name: s.ToolName, State: state}})
			}
		case "result":
			r := line.Result
			if r == nil {
				continue
			}
			if r.Status != "SUCCESS" {
				msg := strings.TrimSpace(r.Response)
				if msg == "" {
					msg = "status " + r.Status
				}
				return nil, errors.New("agy: " + msg)
			}
			return &Result{Session: r.ConversationID, Text: r.Response, Usage: r.Usage}, nil
		}
	}
	return nil, sc.Err()
}
