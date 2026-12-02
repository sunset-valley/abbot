package provider

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// Agy runs the Antigravity CLI over the Agent Client Protocol (`agy acp`),
// one process per turn (see agy_acp.go).
//
// Every turn runs as botd's own agy agent (agyAgent), defined in a Markdown
// file under Home that botd writes. It inherits none of the owner's skills,
// rules, plugins or MCP servers and has only the file and web tools in
// agyTools, plus manage_task, which agy always adds: it lists, inspects or
// stops background tasks without asking, but the agent has no tool that
// starts one. It gets no MCP servers either, not even botd's: agy (1.5.22)
// gives a custom agent that lists its tools no MCP tools, and naming servers
// in its definition makes agy drop it for the default agent with every tool.
// So agy agents cannot use the room, task, routine or browser tools. botd
// also answers every permission request itself (acpTurn.allowed) and refuses
// a session that runs agy's default agent.
//
// Antigravity's terms forbid driving agy from a third-party app on consumer
// plans (docs/antigravity-limits.md); the owner accepted that risk. botd
// therefore runs agy turns one at a time with a pause between them (agyPace)
// and stops every agy turn for a while after a Terms of Service refusal.
type Agy struct {
	// Home is botd's home directory; the agent definitions live in Home/agy.
	Home string
}

// Name implements Provider.
func (Agy) Name() string { return "agy" }

// Detect implements Provider: version from `agy --version`, login and models
// from `agy models` (which needs a signed-in CLI). `agy models` signs in to
// Google, so a good answer is reused for agyModelsTTL instead of asking on
// every check, which no person would do.
func (Agy) Detect(ctx context.Context) protocol.ProviderStatus {
	st := protocol.ProviderStatus{Name: "agy", Models: []protocol.Model{}}
	bin, err := agyLookPath()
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
	if !st.LoggedIn {
		st.Error = "no models; sign in with `agy` on this computer"
	}
	// `agy models` still works on a suspended account; only a run shows it.
	if agySuspended() {
		st.LoggedIn = false
		st.Error = errAgySuspended.Error()
	}
	return st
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
	agentDir, err := writeAgyAgent(a.Home)
	if err != nil {
		return Result{}, err
	}
	release, err := agyPace.acquire(ctx)
	if err != nil {
		return Result{}, ErrCancelled
	}
	defer release()
	if agySuspended() { // refused while this run waited its turn
		return Result{}, errAgySuspended
	}
	res, err := runAgyACP(ctx, bin, agentDir, req, emit)
	if err != nil && strings.Contains(err.Error(), agyToS) {
		agySuspendedAt.Store(time.Now().Unix())
		return Result{}, errAgySuspended
	}
	if err == nil {
		agySuspendedAt.Store(0)
	}
	return res, err
}

// HasMCP reports whether the provider's turns get botd's MCP servers (the
// room, task, routine and browser tools). agy's do not; see Agy.
func HasMCP(provider string) bool { return provider != "agy" }

// agyLookPath finds the agy CLI; tests replace it.
var agyLookPath = func() (string, error) { return lookPath("agy") }

// agyAgent is the name of botd's agy agent.
const agyAgent = "abbot"

// agyTools are the agent's built-in tools. Each must be a name agy knows: an
// unknown one makes agy end every turn at once with no reply.
var agyTools = []string{"read_file", "write_file", "edit_file", "search_web"}

// agyAgentFile is the agent definition. inheritCustomizations: false keeps
// the owner's skills, rules, plugins, subagents and MCP servers out; tools
// limits the built-in tools.
func agyAgentFile() string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + agyAgent + "\n")
	b.WriteString("description: An Abbot agent run by botd\n")
	b.WriteString("mainAgent: true\n")
	b.WriteString("subagent: false\n")
	b.WriteString("inheritCustomizations: false\n")
	b.WriteString("tools: [" + strings.Join(agyTools, ", ") + "]\n")
	b.WriteString("---\n")
	b.WriteString("# Abbot\n\n")
	b.WriteString("You are an agent in Abbot, a chat app where people and agents talk in rooms. " +
		"Each message tells you who you are, where you are and what to do; follow it. " +
		"You have no Abbot tools here: you can read and write files and search the web, " +
		"and your reply is what the room sees.\n")
	return b.String()
}

// writeAgyAgent writes the agent definition and returns the directory to add
// to the session, which holds it at .agents/agents/<name>/agent.md. The
// directory is botd's, outside the room and memory folders, so the agent
// cannot rewrite its own tools. The file is replaced atomically, so a turn
// starting meanwhile never reads it half written.
func writeAgyAgent(home string) (string, error) {
	dir := filepath.Join(home, "agy")
	file := filepath.Join(dir, ".agents", "agents", agyAgent, "agent.md")
	want := agyAgentFile()
	agyAgentMu.Lock()
	defer agyAgentMu.Unlock()
	if got, err := os.ReadFile(file); err == nil && string(got) == want {
		return dir, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(want), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, file); err != nil {
		return "", err
	}
	return dir, nil
}

var agyAgentMu sync.Mutex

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

// parseAgyModels reads "id<TAB>label" lines, skipping anything else (such as
// "Fetching available models...").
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
// after the last one ended, so rooms, agents mentioning agents and routines
// due in the same minute never fire requests back to back.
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
