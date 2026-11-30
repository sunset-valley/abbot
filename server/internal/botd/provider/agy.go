package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// Agy runs the Antigravity CLI, in print mode with stream-json output or,
// with ACP set, as an Agent Client Protocol server (`agy acp`) for one turn.
type Agy struct {
	// ExtraArgs are appended to every print-mode run.
	ExtraArgs []string
	// ACP runs turns over `agy acp` instead of `agy -p`.
	ACP bool
}

// BrowserPerTurn reports whether the browser MCP server reaches agy with each
// turn. Print mode only reads agy's global MCP config (`botd agy-browser on`).
func (a Agy) BrowserPerTurn() bool { return a.ACP }

// Name implements Provider.
func (Agy) Name() string { return "agy" }

// Detect implements Provider: version from `agy --version`, login and models
// from `agy models` (which needs a signed-in CLI). `agy models` signs in to
// Google, so a good answer is reused for agyModelsTTL instead of asking on
// every 10-minute check, which no person would do.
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
	models, ok := agyModelsCache.get(st.Version)
	if !ok {
		out, err := runOutput(ctx, 30*time.Second, bin, "models")
		if err != nil {
			st.Error = "`agy models` failed; sign in with `agy` on this computer"
			return st
		}
		models = parseAgyModels(out)
		if len(models) > 0 {
			agyModelsCache.put(st.Version, models)
		}
	}
	st.Models = models
	st.LoggedIn = len(st.Models) > 0
	// `agy models` still works on a suspended account; only a run shows it.
	if agySuspended() {
		st.LoggedIn = false
		st.Error = errAgySuspended.Error()
	}
	return st
}

// agyModelsTTL is how long a model list is reused. A failed or empty answer
// is not cached, so signing in shows up at the next check.
const agyModelsTTL = 6 * time.Hour

var agyModelsCache modelsCache

type modelsCache struct {
	mu      sync.Mutex
	at      time.Time
	version string
	models  []protocol.Model
}

func (c *modelsCache) get(version string) ([]protocol.Model, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.models == nil || c.version != version || time.Since(c.at) > agyModelsTTL {
		return nil, false
	}
	return c.models, true
}

func (c *modelsCache) put(version string, models []protocol.Model) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at, c.version, c.models = time.Now(), version, models
}

// agyToS is in agy's error when Google has disabled Antigravity for the
// signed-in account ("This service has been disabled in this account for
// violation of Terms of Service").
const agyToS = "violation of Terms of Service"

// agySuspendHold is how long botd stops starting agy runs after a ToS
// refusal. Every further run would be refused too, and retrying a suspended
// account helps nobody; after the hold one run checks again.
const agySuspendHold = time.Hour

var errAgySuspended = errors.New("agy: Google has disabled Antigravity for the signed-in account (Terms of Service). Appeal with Google, or sign agy in with another account; botd retries an hour after the last refusal")

// agySuspendedAt is the Unix time of the last ToS refusal, or 0.
var agySuspendedAt atomic.Int64

func agySuspended() bool {
	at := agySuspendedAt.Load()
	return at != 0 && time.Since(time.Unix(at, 0)) < agySuspendHold
}

// agyPace runs agy one turn at a time, starting each a person-like pause
// after the last one ended, so rooms, agents mentioning agents and the
// librarian never fire requests back to back.
var agyPace = newPacer(15*time.Second, 30*time.Second)

// pacer serializes runs and spaces them out: after a run ends, the next one
// waits minGap plus a random part of jitter.
type pacer struct {
	slot           chan struct{}
	mu             sync.Mutex
	next           time.Time // earliest start of the next run
	minGap, jitter time.Duration
}

func newPacer(minGap, jitter time.Duration) *pacer {
	return &pacer{slot: make(chan struct{}, 1), minGap: minGap, jitter: jitter}
}

// acquire waits for this run's turn and returns the function that ends it.
func (p *pacer) acquire(ctx context.Context) (func(), error) {
	select {
	case p.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p.mu.Lock()
	wait := time.Until(p.next)
	p.mu.Unlock()
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			<-p.slot
			return nil, ctx.Err()
		}
	}
	return func() {
		gap := p.minGap
		if p.jitter > 0 {
			gap += rand.N(p.jitter)
		}
		p.mu.Lock()
		p.next = time.Now().Add(gap)
		p.mu.Unlock()
		<-p.slot
	}, nil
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
		Error          string          `json:"error"`
		Usage          json.RawMessage `json:"usage"`
	} `json:"result"`
}

// Run implements Provider.
func (a Agy) Run(ctx context.Context, req Request, emit func(Event)) (Result, error) {
	if agySuspended() {
		return Result{}, errAgySuspended
	}
	bin, err := agyLookPath()
	if err != nil {
		return Result{}, errors.New("agy is not installed on this computer")
	}
	release, err := agyPace.acquire(ctx)
	if err != nil {
		return Result{}, ErrCancelled
	}
	defer release()
	if agySuspended() { // refused while this run waited its turn
		return Result{}, errAgySuspended
	}
	var res Result
	if a.ACP {
		res, err = runAgyACP(ctx, bin, req, emit)
	} else {
		args := append(agyArgs(req), a.ExtraArgs...)
		res, err = runStreaming(ctx, bin, args, req, "agy", func(r io.Reader) (*Result, error) {
			return parseAgyStream(r, emit)
		})
	}
	if err != nil && strings.Contains(err.Error(), agyToS) {
		agySuspendedAt.Store(time.Now().Unix())
		return Result{}, errAgySuspended
	}
	if err == nil {
		agySuspendedAt.Store(0)
	}
	return res, err
}

// agyLookPath finds the agy CLI; tests replace it.
var agyLookPath = func() (string, error) { return lookPath("agy") }

// agyPermissions are allowed for every run. In print mode nobody can answer
// agy's "Ask" prompts, so a tool that would ask is refused instead: the
// bot-browser MCP tools and web page reading must be allowed up front. The
// rules apply to this run only (--settings is never saved).
var agyPermissions = []string{"mcp(" + BrowserServer + "/*)", "read_url(*)"}

func agyArgs(req Request) []string {
	args := []string{"-p", req.Prompt, "--output-format", "stream-json", "--mode", "accept-edits"}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--effort", req.Effort)
	}
	if req.Session != "" {
		args = append(args, "--conversation", req.Session)
	}
	for _, d := range req.ExtraDirs {
		args = append(args, "--add-dir", d)
	}
	settings, _ := json.Marshal(map[string]any{"permissions": map[string]any{"allow": agyPermissions}})
	return append(args, "--settings", string(settings))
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
				msg := strings.TrimSpace(r.Error)
				if msg == "" {
					msg = strings.TrimSpace(r.Response)
				}
				if msg == "" {
					msg = "status " + r.Status
				}
				if strings.Contains(msg, "authentication") {
					msg += "; sign in again by running `agy` on this computer"
				}
				return nil, errors.New("agy: " + msg)
			}
			return &Result{Session: r.ConversationID, Text: r.Response, Usage: r.Usage}, nil
		}
	}
	return nil, sc.Err()
}
