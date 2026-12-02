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
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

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
	running map[string]*runningTurn // turn ID -> running turn
}

// runningTurn is a turn botd is working on.
type runningTurn struct {
	stop   context.CancelFunc
	roomID string
	done   chan struct{} // closed once the turn has exited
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
	d.running = map[string]*runningTurn{}
	d.mu.Unlock()
	d.Logger.Info("botd.connected", "server", pairing.ServerURL)

	sessCtx, sessCancel := context.WithCancel(ctx)
	defer func() {
		sessCancel()
		d.mu.Lock()
		// The server fails these turns when the connection drops, so stop them.
		for _, t := range d.running {
			t.stop()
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
				if t := d.running[m.TurnID]; t != nil {
					t.stop()
				}
				d.mu.Unlock()
			}
		case protocol.TypeRoomDeleted:
			var m protocol.RoomDeleted
			if json.Unmarshal(env.Data, &m) == nil {
				go d.removeRoom(m.RoomID)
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
		if missing != "" {
			out[i].BrowserMissing = missing
		} else {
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

// memoryInline caps the memory text put in the prompt. Four KB is about a
// thousand tokens per turn: room for a full index and a few short pages,
// small next to the rest of a turn, and a nudge to keep the index terse.
const memoryInline = 4 << 10

// memoryLine tells the agent where its memory is and puts what it holds in
// the prompt, so the agent applies it without first deciding to look. When
// every page fits under memoryInline they are all inlined, index.md first;
// otherwise only index.md is, cut at memoryInline. Nothing is inlined when
// index.md is missing or empty.
func memoryLine(dir string) string {
	const keep = "When you learn something worth keeping for later conversations (the owner's preferences for your kind of work, " +
		"lessons, your own notes), write it there in Markdown and keep index.md listing every page with one line each. " +
		"Never write secrets."
	index, _ := os.ReadFile(filepath.Join(dir, "index.md"))
	if strings.TrimSpace(string(index)) == "" {
		return "\n\n(Your own memory: notes only you keep, at " + dir + ". Its index.md is empty so far. " + keep + ")"
	}
	pages, all := memoryPages(dir)
	var b strings.Builder
	b.WriteString("\n\n(Your own memory: notes only you keep, at " + dir + ". ")
	switch {
	case all:
		b.WriteString("All its pages are below; apply them without being asked. ")
	default:
		b.WriteString("Its index.md is below; apply what it holds without being asked, and read the pages it lists when they could help. ")
		text, cut := truncate(string(index), memoryInline)
		if cut {
			b.WriteString("The index is longer than the " + fmt.Sprint(memoryInline/1024) + " KB shown, so read index.md for the rest. ")
		}
		pages = []memoryPage{{"index.md", text}}
	}
	b.WriteString(keep + ")")
	for _, p := range pages {
		b.WriteString("\n\n<memory-page path=\"" + p.name + "\">\n" + strings.TrimSpace(p.text) + "\n</memory-page>")
	}
	return b.String()
}

type memoryPage struct{ name, text string }

// memoryPages reads the Markdown pages of a memory folder, index.md first,
// and reports whether they all fit in memoryInline together. It stops
// reading once they do not.
func memoryPages(dir string) ([]memoryPage, bool) {
	var pages []memoryPage
	size := 0
	err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(e.Name(), ".") && path != dir {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if size += int(info.Size()); size > memoryInline {
			return filepath.SkipAll
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		pages = append(pages, memoryPage{filepath.ToSlash(rel), string(data)})
		return nil
	})
	if err != nil || size > memoryInline {
		return nil, false
	}
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].name == "index.md" && pages[j].name != "index.md" })
	return pages, true
}

// truncate cuts s to at most n bytes, at the last line break if there is
// one in the second half, and never inside a UTF-8 character.
func truncate(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	s = s[:n]
	if i := strings.LastIndexByte(s, '\n'); i > n/2 {
		s = s[:i]
	}
	return s, true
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

// browserFor describes the browser MCP server for one turn; the agent and
// room are passed as arguments.
func (d *Daemon) browserFor(agentID, dir string) *provider.MCPServer {
	if d.Executable == "" {
		return nil
	}
	return &provider.MCPServer{
		Command: d.Executable,
		Args:    []string{"browser-mcp", "--agent", agentID, "--dir", dir, "--home", d.chrome().Home},
	}
}

// botFor describes the bot MCP server for one turn; the turn ID is passed
// as an argument.
func (d *Daemon) botFor(turnID string) *provider.MCPServer {
	if d.Executable == "" {
		return nil
	}
	return &provider.MCPServer{
		Command: d.Executable,
		Args:    []string{"mcp", "--turn", turnID, "--home", d.chrome().Home},
	}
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

// removeRoom deletes the local copy of a deleted room: every agent's folder
// of its files and the room's memory. Turns still running there are stopped
// first, and the folder goes once they have exited.
func (d *Daemon) removeRoom(roomID string) {
	if !safeID.MatchString(roomID) {
		return
	}
	d.mu.Lock()
	var waits []chan struct{}
	for _, t := range d.running {
		if t.roomID == roomID {
			t.stop()
			waits = append(waits, t.done)
		}
	}
	d.mu.Unlock()
	timeout := time.After(time.Minute)
wait:
	for _, w := range waits {
		select {
		case <-w:
		case <-timeout:
			d.Logger.Warn("botd.room_remove_waited", "room_id", roomID)
			break wait
		}
	}
	dir := filepath.Join(d.Home, "rooms", roomID)
	if err := os.RemoveAll(dir); err != nil {
		d.Logger.Warn("botd.room_remove_failed", "room_id", roomID, "error", err)
		return
	}
	d.Logger.Info("botd.room_removed", "room_id", roomID)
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
	run := &runningTurn{stop: cancel, done: make(chan struct{})}
	if !wiki {
		// A librarian job reading a deleted room is left to finish: what
		// it files outlives the room.
		run.roomID = m.RoomID
	}
	d.mu.Lock()
	d.running[m.TurnID] = run
	d.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			d.mu.Lock()
			if d.running[m.TurnID] == run {
				delete(d.running, m.TurnID)
			}
			d.mu.Unlock()
			close(run.done)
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
				req.Browser = d.browserFor(m.Agent.ID, dir)
			}
			req.Bot = d.botFor(m.TurnID)
		} else if !wiki {
			req.Browser = d.browserFor(m.Agent.ID, dir)
			// A mail discussion is about one email thread: no wiki or memory
			// of earlier conversations.
			if !m.Mail {
				if wikiDir, ok := d.syncWiki(turnCtx, client); ok {
					req.ExtraDirs = []string{wikiDir}
					req.Prompt += wikiLine(wikiDir)
				}
				if memory = d.syncMemory(turnCtx, client, m.Agent.ID); memory != nil {
					req.WritableDirs = []string{memory.Dir}
					req.Prompt += memoryLine(memory.Dir)
				}
			}
			if !m.DM {
				if roomDir, ok := d.syncRoomMemory(turnCtx, client, m.RoomID); ok {
					req.ExtraDirs = append(req.ExtraDirs, roomDir)
					req.Prompt += roomMemoryLine(roomDir, m.Tools && provider.HasMCP(p.Name()))
				}
			}
			if m.Tools {
				req.Bot = d.botFor(m.TurnID)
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
			d.send(protocol.TypeTurnDone, protocol.TurnDone{TurnID: m.TurnID, Session: res.Session, Text: res.Text, Final: res.Final, Usage: res.Usage, Files: changed})
		}
	}()
}
