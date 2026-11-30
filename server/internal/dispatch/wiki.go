package dispatch

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// MetaLibrarian is the meta key holding the librarian agent's ID.
const MetaLibrarian = "librarian_agent_id"

// EventWikiChanged tells clients to refresh the wiki and its job list.
const EventWikiChanged = "wiki.changed"

// WikiConfig controls when rooms are ingested.
type WikiConfig struct {
	Idle    time.Duration // a room this quiet is ingested
	Count   int           // or once it has this many new messages
	Every   time.Duration // how often to check
	Timeout time.Duration // a job running longer is failed
}

// DefaultWikiConfig is the design's schedule.
var DefaultWikiConfig = WikiConfig{Idle: 10 * time.Minute, Count: 50, Every: 30 * time.Second, Timeout: 30 * time.Minute}

const (
	wikiBatch      = 200             // messages per job
	wikiRetryAfter = 5 * time.Minute // wait after a failed job before retrying its room
)

// RunWiki schedules ingest jobs until ctx ends.
func (d *Dispatcher) RunWiki(ctx context.Context, cfg WikiConfig) {
	d.mu.Lock()
	d.wikiCfg = cfg
	d.mu.Unlock()
	t := time.NewTicker(cfg.Every)
	defer t.Stop()
	for {
		d.WikiTick(ctx, false)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// WikiStatus says whether a job is running.
func (d *Dispatcher) WikiRunning() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.wikiTurn != nil
}

// WikiTick starts the next ingest job if one is due. force ignores the idle
// and count thresholds and earlier failures (the owner's "Ingest now"). It
// returns a reason when nothing started.
func (d *Dispatcher) WikiTick(ctx context.Context, force bool) string {
	d.mu.Lock()
	running := d.wikiTurn
	cfg := d.wikiCfg
	if force {
		// Keep forcing the follow-up jobs until every room is read.
		d.wikiForce = true
	}
	force = d.wikiForce
	d.mu.Unlock()
	reason := d.wikiTick(ctx, running, cfg, force, "")
	if reason != "" && running == nil {
		d.mu.Lock()
		d.wikiForce = false
		d.mu.Unlock()
	}
	return reason
}

// WikiIngestRoom starts a job for one room now, whatever its thresholds
// (the room panel's "Organize now"). It returns a reason when nothing
// started.
func (d *Dispatcher) WikiIngestRoom(ctx context.Context, roomID string) string {
	room, err := d.store.GetRoom(ctx, roomID)
	if err != nil {
		return "No such conversation."
	}
	if !room.Memory {
		return "Memory is off for this conversation."
	}
	d.mu.Lock()
	running := d.wikiTurn
	cfg := d.wikiCfg
	d.mu.Unlock()
	return d.wikiTick(ctx, running, cfg, true, roomID)
}

// WikiRunningRoom returns the room the running job reads, if any.
func (d *Dispatcher) WikiRunningRoom() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.wikiTurn == nil {
		return ""
	}
	return d.wikiTurn.roomID
}

func (d *Dispatcher) wikiTick(ctx context.Context, running *turn, cfg WikiConfig, force bool, only string) string {
	if cfg.Every == 0 {
		cfg = DefaultWikiConfig
	}
	if running != nil {
		if time.Since(running.started) > cfg.Timeout {
			d.fail(running, store.StatusFailed, "The librarian did not finish in time.")
		}
		return "A job is already running."
	}
	librarian, err := d.store.GetMeta(ctx, MetaLibrarian)
	if err != nil || librarian == "" {
		return "Choose a librarian agent first."
	}
	agent, err := d.store.GetAgent(ctx, librarian)
	if err != nil {
		return "The librarian agent no longer exists."
	}
	d.mu.Lock()
	conn := d.conns[agent.ComputerID]
	d.mu.Unlock()
	if conn == nil {
		return "The librarian's computer is offline."
	}
	if !force {
		// Most failures are the librarian's, not one room's (its provider
		// is signed out or refuses), so a failure pauses every room.
		d.mu.Lock()
		lastFail := d.wikiLastFail
		d.mu.Unlock()
		if time.Since(lastFail) < wikiRetryAfter {
			return "Waiting after a failed job."
		}
	}
	backlogs, err := d.store.WikiBacklogs(ctx)
	if err != nil {
		d.logger.Error("wiki.backlog_failed", "error", err)
		return "Could not read the rooms."
	}
	for _, b := range backlogs {
		if only != "" && b.RoomID != only {
			continue
		}
		if b.Streamed {
			if only != "" {
				return "Wait for the replies to finish."
			}
			continue // wait until the room's replies finish
		}
		if !force {
			d.mu.Lock()
			failed := d.wikiFailedAt[b.RoomID]
			d.mu.Unlock()
			if time.Since(failed) < wikiRetryAfter {
				continue
			}
			if b.Count < cfg.Count && time.Since(b.LastAt) < cfg.Idle {
				continue
			}
		}
		if started, err := d.startWikiJob(ctx, agent, conn, b); err != nil {
			d.logger.Error("wiki.start_failed", "room_id", b.RoomID, "error", err)
		} else if started {
			return ""
		}
	}
	return "Nothing new to remember."
}

// startWikiJob runs the librarian on a room's next batch. A batch with
// nothing to remember (all excluded) just moves the checkpoint.
func (d *Dispatcher) startWikiJob(ctx context.Context, agent store.Agent, conn Conn, b store.WikiBacklog) (bool, error) {
	room, err := d.store.GetRoom(ctx, b.RoomID)
	if err != nil {
		return false, err
	}
	batch, err := d.store.MessagesFrom(ctx, room.ID, b.FromSeq, wikiBatch)
	if err != nil || len(batch) == 0 {
		return false, err
	}
	toSeq := batch[len(batch)-1].Seq
	var msgs []store.Message
	for _, m := range batch {
		if m.Memory && strings.TrimSpace(m.Body) != "" {
			msgs = append(msgs, m)
		}
	}
	if len(msgs) == 0 {
		return false, d.store.SetWikiCheckpoint(ctx, room.ID, toSeq)
	}
	owned, err := d.store.OwnerWikiPages(ctx)
	if err != nil {
		return false, err
	}
	computer, err := d.store.GetComputer(ctx, agent.ComputerID)
	if err != nil {
		return false, err
	}
	profile := LibrarianFor(agent, computer)
	t := &turn{
		id: ids.New("turn"), key: agent.ID + "|wiki", agentID: agent.ID, roomID: room.ID,
		computerID: agent.ComputerID, wikiJob: ids.New("wjob"),
		fromSeq: batch[0].Seq, toSeq: toSeq, started: time.Now(),
	}
	if err := d.store.CreateWikiJob(ctx, store.WikiJob{ID: t.wikiJob, RoomID: room.ID, AgentID: agent.ID, FromSeq: t.fromSeq, ToSeq: toSeq}); err != nil {
		return false, err
	}
	d.mu.Lock()
	if d.wikiTurn != nil {
		d.mu.Unlock()
		d.store.FinishWikiJob(ctx, t.wikiJob, "failed", "another job started first", "", nil)
		return false, nil
	}
	d.wikiTurn = t
	d.byID[t.id] = t
	d.mu.Unlock()
	d.logger.Info("wiki.job_started", "job_id", t.wikiJob, "room_id", room.ID, "messages", len(msgs))
	d.hub.Publish(hub.Event{Type: EventWikiChanged, Data: map[string]string{"job_id": t.wikiJob}})
	err = conn.Send(protocol.TypeTurnStart, protocol.TurnStart{
		TurnID: t.id, Kind: protocol.KindWiki, JobID: t.wikiJob, RoomID: room.ID,
		Agent:  protocol.TurnAgent{ID: agent.ID, Name: agent.Name, Provider: agent.Provider, Model: profile.Model, Effort: profile.Effort},
		Prompt: LibrarianPrompt(room, msgs, owned),
	})
	if err != nil {
		d.fail(t, store.StatusFailed, "Could not reach the librarian's computer.")
	}
	return true, nil
}

func (d *Dispatcher) wikiComplete(t *turn, m protocol.TurnDone) {
	ctx := context.Background()
	if err := d.store.SetWikiCheckpoint(ctx, t.roomID, t.toSeq); err != nil {
		d.logger.Error("wiki.checkpoint_failed", "error", err)
	}
	d.store.FinishWikiJob(ctx, t.wikiJob, "complete", "", wikiSummary(m.Text), m.Files)
	d.logger.Info("wiki.job_done", "job_id", t.wikiJob, "changed", len(m.Files))
	d.release(t)
	d.hub.Publish(hub.Event{Type: EventWikiChanged, Data: map[string]string{"job_id": t.wikiJob}})
	go d.WikiTick(context.Background(), false) // more backlog may be due
}

func (d *Dispatcher) wikiFail(t *turn, status, reason string) {
	ctx := context.Background()
	if status == store.StatusCancelled && reason == "" {
		reason = "Stopped."
	}
	d.store.FinishWikiJob(ctx, t.wikiJob, "failed", reason, "", nil)
	d.logger.Warn("wiki.job_failed", "job_id", t.wikiJob, "reason", reason)
	d.mu.Lock()
	d.wikiFailedAt[t.roomID] = time.Now()
	d.wikiLastFail = time.Now()
	// A failure ends "Remember now": forcing on would retry at once, every
	// tick, when the librarian itself is the problem (signed out, blocked).
	d.wikiForce = false
	d.mu.Unlock()
	d.release(t)
	d.hub.Publish(hub.Event{Type: EventWikiChanged, Data: map[string]string{"job_id": t.wikiJob}})
}

// WikiSourceFor returns what a running job is reading, if the job belongs to
// that computer; daemon writes to the wiki are only accepted then.
func (d *Dispatcher) WikiSourceFor(computerID, jobID string) (store.WikiSource, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.wikiTurn
	if t == nil || t.wikiJob != jobID || t.computerID != computerID {
		return store.WikiSource{}, false
	}
	return store.WikiSource{RoomID: t.roomID, FromSeq: t.fromSeq, ToSeq: t.toSeq}, true
}

// wikiSummaryLen caps a job's summary, in characters.
const wikiSummaryLen = 200

// wikiSummary keeps the librarian's closing line: the prompt asks it to end
// with one short line, and some providers also send their narration ("I'll
// read the index first…") as reply text before it.
func wikiSummary(text string) string {
	paras := strings.Split(strings.TrimSpace(text), "\n\n")
	s := strings.Join(strings.Fields(paras[len(paras)-1]), " ")
	if r := []rune(s); len(r) > wikiSummaryLen {
		s = strings.TrimSpace(string(r[:wikiSummaryLen-1])) + "…"
	}
	return s
}

// LibrarianPrompt asks the librarian to fold a room's messages into the wiki.
func LibrarianPrompt(room store.Room, msgs []store.Message, ownerPages []string) string {
	var b strings.Builder
	b.WriteString(`You are the librarian of a wiki that is the long-term memory of a group of AI agents and their owner. Your working directory is the wiki: Markdown pages, with index.md listing every page.

Read index.md and the pages related to the conversation below, then update the wiki with what is worth remembering from it: facts about the owner and the people they mention, projects, decisions and their reasons, preferences, plans, and how-to knowledge. Skip small talk, greetings and anything only useful in the moment.

Rules:
- One topic per page. Use lowercase hyphenated file names in folders such as people/, projects/, decisions/ and notes/ (for example projects/garden.md). Update an existing page rather than creating a near duplicate, and merge duplicates you find.
- After each fact, cite where it came from as (room "` + room.Name + `", #seq) using the message numbers below.
- When something contradicts a page, keep both with their dates and say which is newer; do not silently overwrite.
- Keep index.md current: one line per page, "- [Title](path.md): one-line summary".
- Only write Markdown pages. Do not touch anything outside this directory.
`)
	if len(ownerPages) > 0 {
		b.WriteString("- The owner last edited these pages; keep what they wrote, only add to it: " + strings.Join(ownerPages, ", ") + ".\n")
	}
	b.WriteString("\nWhen you are done, reply with one short line saying what you changed, or \"No changes\".\n\n")
	fmt.Fprintf(&b, "Conversation in room %q:\n", room.Name)
	for _, m := range msgs {
		fmt.Fprintf(&b, "\n[#%d] %s (%s): %s\n", m.Seq, m.AuthorName, m.CreatedAt.Format("2006-01-02 15:04"), m.Body)
	}
	return b.String()
}
