// Package daemon is botd's connection to the server: it keeps the WebSocket
// up, reports providers, and runs the turns the server sends.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/sunset-valley/abbot/server/internal/botd/botmcp"
	"github.com/sunset-valley/abbot/server/internal/botd/browser"
	"github.com/sunset-valley/abbot/server/internal/botd/config"
	"github.com/sunset-valley/abbot/server/internal/botd/provider"
	"github.com/sunset-valley/abbot/server/internal/botd/workspace"
	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// ErrUnpaired means the server no longer accepts this computer's token.
var ErrUnpaired = errors.New("the server rejected this computer's token; pair it again with `botd pair`")

// redetectEvery is how often provider status is refreshed while connected,
// so a CLI installed or signed in later shows up without a restart.
const redetectEvery = 10 * time.Minute

// Daemon runs turns for one paired computer.
type Daemon struct {
	Pairing   config.Pairing
	Home      string
	Version   string
	Providers []provider.Provider
	Logger    *slog.Logger
	// Executable is botd's own path, which provider CLIs start as the
	// browser MCP server. Empty disables the browser.
	Executable string

	mu      sync.Mutex
	conn    *websocket.Conn
	running map[string]context.CancelFunc
}

// Run connects and reconnects with backoff until ctx ends or the token is
// rejected.
func (d *Daemon) Run(ctx context.Context) error {
	backoff := time.Second
	for {
		started := time.Now()
		err := d.session(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrUnpaired) {
			return err
		}
		if time.Since(started) > time.Minute {
			backoff = time.Second // the connection was healthy; retry fast
		}
		d.Logger.Warn("botd.disconnected", "error", err, "retry_in_s", backoff.Seconds())
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func connectURL(server string) string {
	u := strings.TrimRight(server, "/")
	u = strings.Replace(u, "https://", "wss://", 1)
	u = strings.Replace(u, "http://", "ws://", 1)
	return u + "/api/daemon/connect"
}

func (d *Daemon) session(ctx context.Context) error {
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	pairing := d.pairing()
	conn, res, err := websocket.Dial(dialCtx, connectURL(pairing.ServerURL), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + pairing.Token}},
	})
	cancel()
	if err != nil {
		if res != nil && res.StatusCode == http.StatusUnauthorized {
			return ErrUnpaired
		}
		return err
	}
	conn.SetReadLimit(4 << 20)
	d.mu.Lock()
	d.conn = conn
	d.running = map[string]context.CancelFunc{}
	d.mu.Unlock()
	d.Logger.Info("botd.connected", "server", pairing.ServerURL)

	sessCtx, sessCancel := context.WithCancel(ctx)
	defer func() {
		sessCancel()
		d.mu.Lock()
		// The server fails these turns when the connection drops, so stop them.
		for _, stop := range d.running {
			stop()
		}
		d.conn = nil
		d.mu.Unlock()
		conn.Close(websocket.StatusNormalClosure, "")
	}()

	go d.reportLoop(sessCtx)
	for {
		_, data, err := conn.Read(sessCtx)
		if err != nil {
			return err
		}
		var env protocol.Envelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch env.Type {
		case protocol.TypeTurnStart:
			var m protocol.TurnStart
			if json.Unmarshal(env.Data, &m) == nil {
				d.startTurn(sessCtx, m)
			}
		case protocol.TypeToken:
			var m protocol.Token
			if json.Unmarshal(env.Data, &m) == nil {
				d.saveToken(m)
			}
		case protocol.TypeBrowser:
			var m protocol.Browser
			if json.Unmarshal(env.Data, &m) == nil {
				go d.browser(sessCtx, m)
			}
		case protocol.TypeTurnCancel:
			var m protocol.TurnCancel
			if json.Unmarshal(env.Data, &m) == nil {
				d.mu.Lock()
				if stop := d.running[m.TurnID]; stop != nil {
					stop()
				}
				d.mu.Unlock()
			}
		}
	}
}

func (d *Daemon) reportLoop(ctx context.Context) {
	for {
		d.send(protocol.TypeHello, protocol.Hello{Version: d.Version, Providers: d.detect(ctx)})
		select {
		case <-ctx.Done():
			return
		case <-time.After(redetectEvery):
		}
	}
}

func (d *Daemon) detect(ctx context.Context) []protocol.ProviderStatus {
	out := make([]protocol.ProviderStatus, len(d.Providers))
	var wg sync.WaitGroup
	for i, p := range d.Providers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = p.Detect(ctx)
		}()
	}
	wg.Wait()
	// The browser needs Chrome and Chrome DevTools MCP on this computer.
	missing := ""
	switch {
	case d.Executable == "":
		missing = "botd runs without an executable path"
	case !browser.Installed():
		missing = "Google Chrome is not installed"
	default:
		if _, err := browser.FindDevTools(ctx); err != nil {
			missing = err.Error()
		}
	}
	for i := range out {
		switch {
		case missing != "":
			out[i].BrowserMissing = missing
		case out[i].Name == "agy" && !browser.AgyRegistered():
			// agy only reads MCP servers from its global config.
			out[i].BrowserMissing = "run `botd agy-browser on`"
		default:
			out[i].Browser = true
		}
	}
	return out
}

func (d *Daemon) chrome() browser.Chrome {
	home, err := filepath.Abs(d.Home)
	if err != nil {
		home = d.Home
	}
	return browser.Chrome{Home: home}
}

func (d *Daemon) pairing() config.Pairing {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Pairing
}

// saveToken stores a rotated computer token before confirming it, so the
// server only retires the old token once this computer can use the new one.
func (d *Daemon) saveToken(m protocol.Token) {
	res := protocol.TokenSaved{RequestID: m.RequestID}
	d.mu.Lock()
	p := d.Pairing
	p.Token = m.Token
	err := config.SavePairing(d.Home, p)
	if err == nil {
		d.Pairing = p
	}
	d.mu.Unlock()
	if err != nil {
		res.Error = err.Error()
		d.Logger.Error("botd.token_save_failed", "error", err)
	} else {
		d.Logger.Info("botd.token_rotated")
	}
	d.send(protocol.TypeTokenSaved, res)
}

// syncWiki refreshes the agents' read-only copy of the wiki and returns its
// folder, or false if the wiki is empty or could not be synced (a turn never
// fails for lack of memory).
func (d *Daemon) syncWiki(ctx context.Context, client *workspace.Client) (string, bool) {
	dir, err := filepath.Abs(filepath.Join(d.Home, "wiki"))
	if err != nil {
		return "", false
	}
	ws := &workspace.Workspace{Client: client, Dir: dir, State: dir + ".sync.json", Endpoint: "/api/daemon/wiki/files"}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := ws.Pull(ctx); err != nil {
		d.Logger.Warn("botd.wiki_sync_failed", "error", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return "", false
	}
	return dir, true
}

// syncMemory pulls the agent's own memory into ~/.bot/agents/<id>/memory/
// and returns its sync, or nil if it could not be pulled (a turn never fails
// for lack of memory). The folder is given even when empty, so the agent can
// start it.
func (d *Daemon) syncMemory(ctx context.Context, client *workspace.Client, agentID string) *workspace.Workspace {
	if !safeID.MatchString(agentID) {
		return nil
	}
	dir, err := filepath.Abs(filepath.Join(d.Home, "agents", agentID, "memory"))
	if err != nil {
		return nil
	}
	ws := &workspace.Workspace{
		Client: client, Dir: dir, State: dir + ".sync.json", KeepLocal: true,
		Endpoint: "/api/daemon/agents/" + agentID + "/memory/files",
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := ws.Pull(ctx); err != nil {
		d.Logger.Warn("botd.memory_sync_failed", "agent_id", agentID, "error", err)
		return nil
	}
	return ws
}

// Prompt lines naming the agent's memory folders.
func wikiLine(dir string) string {
	return "\n\n(Shared memory: a wiki of what earlier conversations established, at " + dir +
		". Start at index.md and each page's description (its first lines) and read only the pages that could help. " +
		"A line marked CONFLICT is an open disagreement between sources; do not treat either side as settled. " +
		"The wiki can lag behind reality, so check a fact the task depends on before relying on it. " +
		"It is read-only; the librarian writes it from conversations.)"
}

func memoryLine(dir string) string {
	return "\n\n(Your own memory: notes only you keep, at " + dir + ". Read index.md there first. " +
		"When you learn something worth keeping for later conversations (the owner's preferences for your kind of work, " +
		"lessons, your own notes), write it there in Markdown and keep index.md listing every page with one line each. " +
		"Never write secrets.)"
}

// maxShot keeps a live-view JPEG well inside the daemon frame limit.
const maxShot = 2 << 20

// browser runs one browser request from the owner.
func (d *Daemon) browser(ctx context.Context, m protocol.Browser) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	res := protocol.BrowserDone{RequestID: m.RequestID}
	switch m.Action {
	case protocol.BrowserOpen:
		if err := browser.OpenWindow(ctx, d.chrome()); err != nil {
			res.Error = err.Error()
		}
	case protocol.BrowserScreenshot:
		img, err := browser.CaptureFront(ctx, d.chrome())
		switch {
		case errors.Is(err, browser.ErrNoPage):
			res.NoWindow = true
		case err != nil:
			res.Error = err.Error()
		case len(img) > maxShot:
			// Base64 in a frame must stay under the 4 MB WebSocket limit.
			res.Error = "the screenshot is too large to send"
		default:
			res.Image = img
		}
	case protocol.BrowserStatus:
		res.NoWindow = !browser.HasPage(ctx, d.chrome())
	default:
		res.Error = "unknown browser action " + m.Action
	}
	d.send(protocol.TypeBrowserDone, res)
}

// browserFor describes the browser MCP server for one turn. Codex and Claude
// get the agent and room as arguments; agy, whose MCP config is global, gets
// them through the environment.
func (d *Daemon) browserFor(agentID, dir string) (*provider.MCPServer, []string) {
	if d.Executable == "" {
		return nil, nil
	}
	home := d.chrome().Home
	srv := &provider.MCPServer{
		Command: d.Executable,
		Args:    []string{"browser-mcp", "--agent", agentID, "--dir", dir, "--home", home},
	}
	env := []string{
		browser.EnvAgent + "=" + agentID,
		browser.EnvDir + "=" + dir,
		browser.EnvHome + "=" + home,
	}
	return srv, env
}

// botFor describes the bot MCP server for one turn: the turn ID as a flag
// for Codex, Claude and OpenCode, and in the environment for agy.
func (d *Daemon) botFor(turnID string, env []string) (*provider.MCPServer, []string) {
	if d.Executable == "" {
		return nil, env
	}
	return &provider.MCPServer{
		Command: d.Executable,
		Args:    []string{"mcp", "--turn", turnID, "--home", d.chrome().Home},
	}, append(env, botmcp.EnvTurn+"="+turnID, browser.EnvHome+"="+d.chrome().Home)
}

func (d *Daemon) send(typ string, data any) {
	frame, err := protocol.Encode(typ, data)
	if err != nil {
		return
	}
	d.mu.Lock()
	conn := d.conn
	d.mu.Unlock()
	if conn == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, frame); err != nil {
		d.Logger.Warn("botd.send_failed", "type", typ, "error", err)
	}
}

func (d *Daemon) provider(name string) provider.Provider {
	for _, p := range d.Providers {
		if p.Name() == name {
			return p
		}
	}
	return nil
}

var safeID = regexp.MustCompile(`^[a-z]+_[0-9a-f]{32}$`)

// RoomDir is one agent's own copy of a room's files. Each agent of the
// computer works in its own folder, so the files a turn changed are that
// agent's even when two of them run in the room at once.
func RoomDir(home, roomID, agentID string) (string, error) {
	if !safeID.MatchString(roomID) {
		return "", fmt.Errorf("invalid room id %q", roomID)
	}
	if !safeID.MatchString(agentID) {
		return "", fmt.Errorf("invalid agent id %q", agentID)
	}
	return filepath.Join(home, "rooms", roomID, agentID), nil
}

// syncRoomMemory writes the room's brief and notes into the read-only
// ~/.bot/rooms/<room>/memory/ and returns the folder, or false for a DM or
// when it could not be fetched.
func (d *Daemon) syncRoomMemory(ctx context.Context, client *workspace.Client, roomID string) (string, bool) {
	dir, err := filepath.Abs(filepath.Join(d.Home, "rooms", roomID, "memory"))
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out struct {
		Files map[string]string `json:"files"`
	}
	if err := client.GetJSON(ctx, "/api/daemon/rooms/"+roomID+"/memory", &out); err != nil {
		d.Logger.Warn("botd.room_memory_failed", "room_id", roomID, "error", err)
		return "", false
	}
	if len(out.Files) == 0 {
		return "", false
	}
	if err := workspace.WriteFiles(dir, out.Files); err != nil {
		d.Logger.Warn("botd.room_memory_failed", "room_id", roomID, "error", err)
		return "", false
	}
	return dir, true
}

func roomMemoryLine(dir string, tools bool) string {
	line := "\n\n(Room memory, read-only, at " + dir + ": brief.md is the owner's brief for this room, notes.md the room's notes, tasks.md its task board."
	if tools {
		line += " Use the room_note tool to add a decision, finding or status worth keeping for everyone in the room, " +
			"and task_create / task_update to hand work to other agents and report on your tasks."
	}
	return line + ")"
}

func (d *Daemon) startTurn(ctx context.Context, m protocol.TurnStart) {
	fail := func(code, msg string) {
		d.send(protocol.TypeTurnFailed, protocol.TurnFailed{TurnID: m.TurnID, Code: code, Message: msg})
	}
	p := d.provider(m.Agent.Provider)
	if p == nil {
		fail(protocol.CodeProviderMissing, fmt.Sprintf("botd on this computer does not support the %s provider", m.Agent.Provider))
		return
	}
	wiki := m.Kind == protocol.KindWiki
	if wiki && !safeID.MatchString(m.JobID) {
		fail(protocol.CodeProviderError, "invalid wiki job")
		return
	}
	var dir string
	var err error
	if wiki {
		dir = filepath.Join(d.Home, "wiki-work")
	} else {
		dir, err = RoomDir(d.Home, m.RoomID, m.Agent.ID)
	}
	if err == nil {
		dir, err = filepath.Abs(dir)
	}
	if err == nil {
		err = os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		fail(protocol.CodeProviderError, "could not prepare the working folder: "+err.Error())
		return
	}
	pairing := d.pairing()
	client := &workspace.Client{ServerURL: pairing.ServerURL, Token: pairing.Token}
	ws := &workspace.Workspace{Client: client, RoomID: m.RoomID, Dir: dir, State: dir + ".sync.json"}
	if wiki {
		// The librarian edits a working copy of the wiki; its writes are
		// accepted only while this job runs.
		ws.Endpoint = "/api/daemon/wiki/jobs/" + m.JobID + "/files"
	}
	turnCtx, cancel := context.WithCancel(ctx)
	d.mu.Lock()
	d.running[m.TurnID] = cancel
	d.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			d.mu.Lock()
			delete(d.running, m.TurnID)
			d.mu.Unlock()
		}()
		log := d.Logger.With("turn_id", m.TurnID, "agent", m.Agent.Name, "provider", p.Name())
		log.Info("botd.turn_started")
		if err := ws.Pull(turnCtx); err != nil {
			log.Warn("botd.pull_failed", "error", err)
			fail(protocol.CodeProviderError, "could not sync the room files: "+err.Error())
			return
		}
		req := provider.Request{Prompt: m.Prompt, Session: m.Session, Model: m.Agent.Model, Effort: m.Agent.Effort, Dir: dir}
		var memory *workspace.Workspace
		if m.Routine != nil {
			// A routine run sends as little as it can: only the browser if
			// the routine asks for it, and the bot server for routine_update.
			if m.Routine.Browser {
				req.Browser, req.Env = d.browserFor(m.Agent.ID, dir)
			}
			req.Bot, req.Env = d.botFor(m.TurnID, req.Env)
		} else if !wiki {
			req.Browser, req.Env = d.browserFor(m.Agent.ID, dir)
			if wikiDir, ok := d.syncWiki(turnCtx, client); ok {
				req.ExtraDirs = []string{wikiDir}
				req.Prompt += wikiLine(wikiDir)
			}
			if memory = d.syncMemory(turnCtx, client, m.Agent.ID); memory != nil {
				req.WritableDirs = []string{memory.Dir}
				req.Prompt += memoryLine(memory.Dir)
			}
			if !m.DM {
				if roomDir, ok := d.syncRoomMemory(turnCtx, client, m.RoomID); ok {
					req.ExtraDirs = append(req.ExtraDirs, roomDir)
					req.Prompt += roomMemoryLine(roomDir, m.Tools)
				}
			}
			if m.Tools {
				req.Bot, req.Env = d.botFor(m.TurnID, req.Env)
			}
		}
		res, err := p.Run(turnCtx, req, func(e provider.Event) {
			switch {
			case e.Session != "":
				d.send(protocol.TypeTurnSession, protocol.TurnSession{TurnID: m.TurnID, Session: e.Session})
			case e.Tool != nil:
				d.send(protocol.TypeTurnTool, protocol.TurnTool{TurnID: m.TurnID, Name: e.Tool.Name, State: e.Tool.State})
			case e.Text != "":
				d.send(protocol.TypeTurnText, protocol.TurnText{TurnID: m.TurnID, Delta: e.Text})
			}
		})
		// Upload whatever the agent wrote, even when the turn failed, so work
		// is never stranded on one computer.
		pushCtx, pushCancel := context.WithTimeout(context.Background(), 5*time.Minute)
		changed, pushErr := ws.Push(pushCtx)
		pushCancel()
		if pushErr != nil {
			log.Warn("botd.push_failed", "error", pushErr)
		}
		if memory != nil {
			// Memory is uploaded separately and never shows as file chips.
			memCtx, memCancel := context.WithTimeout(context.Background(), 2*time.Minute)
			if _, err := memory.Push(memCtx); err != nil {
				log.Warn("botd.memory_push_failed", "error", err)
			}
			memCancel()
		}
		switch {
		case errors.Is(err, provider.ErrCancelled):
			log.Info("botd.turn_cancelled")
			fail(protocol.CodeCancelled, "")
		case err != nil:
			log.Warn("botd.turn_failed", "error", err)
			fail(protocol.CodeProviderError, err.Error())
		default:
			log.Info("botd.turn_done")
			d.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: m.TurnID, Session: res.Session, Text: res.Text, Usage: res.Usage, Files: changed})
		}
	}()
}
