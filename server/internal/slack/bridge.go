package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sunset-valley/abbot/server/internal/dispatch"
	"github.com/sunset-valley/abbot/server/internal/files"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// updateEvery throttles chat.update per message while an agent streams;
// chat.update allows roughly one call per second per channel.
const updateEvery = 1500 * time.Millisecond

// maxText keeps posts under Slack's 40,000 character limit.
const maxText = 39000

// Bridge mirrors linked rooms to Slack and Slack messages into rooms.
type Bridge struct {
	Client     *Client
	Store      *store.Store
	Hub        *hub.Hub
	Dispatcher *dispatch.Dispatcher
	Files      *files.Store
	OwnerID    string // the only Slack user the bridge listens to
	Logger     *slog.Logger

	mu        sync.Mutex
	connected bool
	dirty     map[string]bool      // message IDs whose Slack copy is stale
	seen      map[string]time.Time // channel|ts of handled Slack messages
	shared    map[string]bool      // messages whose files were already uploaded
	held      map[string]bool      // optional replies kept off Slack until done
	inbound   chan Envelope
}

// Connected reports whether Socket Mode is up.
func (b *Bridge) Connected() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.connected
}

func (b *Bridge) setConnected(v bool) {
	b.mu.Lock()
	b.connected = v
	b.mu.Unlock()
}

// Run connects and mirrors until ctx ends.
func (b *Bridge) Run(ctx context.Context) {
	b.dirty = map[string]bool{}
	b.seen = map[string]time.Time{}
	b.shared = map[string]bool{}
	b.held = map[string]bool{}
	b.inbound = make(chan Envelope, 256)
	go b.outbound(ctx)
	go b.updater(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case env := <-b.inbound:
				b.handleEvent(ctx, env)
			}
		}
	}()
	b.socket(ctx, b.handle)
}

// handle runs inside the acknowledgement window: commands answer at once,
// events go to one worker so messages keep their order.
func (b *Bridge) handle(ctx context.Context, env Envelope) any {
	switch env.Type {
	case "slash_commands":
		var c struct {
			Text      string `json:"text"`
			UserID    string `json:"user_id"`
			ChannelID string `json:"channel_id"`
		}
		if json.Unmarshal(env.Payload, &c) != nil {
			return nil
		}
		return map[string]string{"text": b.command(ctx, c.UserID, c.ChannelID, c.Text)}
	case "events_api":
		select {
		case b.inbound <- env:
		default:
			b.Logger.Warn("slack.inbound_full")
		}
	}
	return nil
}

// ---- Commands ----

const help = "Commands:\n• `/bot link <room>`: link this channel or DM to a room\n• `/bot link @<agent>`: link it to your direct messages with that agent\n• `/bot unlink`: remove the link\n• `/bot rooms`: list rooms and direct messages\n• `/bot routines`: list the linked conversation's routines\n• `/bot routine pause|resume <name>`: pause or resume one\nThen write here; in a room, mention agents with @name."

func (b *Bridge) command(ctx context.Context, user, channel, text string) string {
	if user != b.OwnerID {
		return "Only the owner can use this bot."
	}
	verb, arg, _ := strings.Cut(strings.TrimSpace(text), " ")
	arg = strings.TrimSpace(arg)
	switch strings.ToLower(verb) {
	case "link":
		if arg == "" {
			return "Usage: `/bot link <room>` or `/bot link @<agent>`"
		}
		if name, ok := strings.CutPrefix(arg, "@"); ok {
			return b.linkDM(ctx, channel, name)
		}
		room, err := b.findRoom(ctx, arg)
		if err != nil {
			return err.Error()
		}
		if err := b.Store.LinkSlack(ctx, channel, room.ID); err != nil {
			return "Could not link: " + err.Error()
		}
		agents, _ := b.Store.RoomAgents(ctx, room.ID)
		names := make([]string, len(agents))
		for i, a := range agents {
			names[i] = "@" + a.Name
		}
		msg := "Linked to *" + room.Name + "*. Messages here go to the room, and its replies come back here."
		if len(names) > 0 {
			msg += " Agents: " + strings.Join(names, ", ") + "."
		}
		return msg
	case "unlink":
		if err := b.Store.UnlinkSlack(ctx, channel); errors.Is(err, store.ErrNotFound) {
			return "This channel is not linked."
		} else if err != nil {
			return "Could not unlink: " + err.Error()
		}
		return "Unlinked."
	case "routines":
		return b.listRoutines(ctx, channel)
	case "routine":
		action, name, _ := strings.Cut(arg, " ")
		return b.toggleRoutine(ctx, channel, strings.ToLower(action), strings.TrimSpace(name))
	case "rooms":
		rooms, err := b.Store.ListRooms(ctx)
		if err != nil {
			return "Could not list rooms."
		}
		linked, _ := b.Store.SlackRoom(ctx, channel)
		var roomLines, dmLines []string
		for _, r := range rooms {
			mark := ""
			if r.ID == linked {
				mark = " (linked here)"
			}
			if r.IsDM() {
				dmLines = append(dmLines, "• @"+r.Name+mark)
			} else {
				roomLines = append(roomLines, "• "+r.Name+mark)
			}
		}
		if len(roomLines) == 0 && len(dmLines) == 0 {
			return "No rooms yet. Create one in the web app, or link a direct message with `/bot link @<agent>`."
		}
		var out []string
		if len(roomLines) > 0 {
			out = append(out, "*Rooms*\n"+strings.Join(roomLines, "\n"))
		}
		if len(dmLines) > 0 {
			out = append(out, "*Direct messages*\n"+strings.Join(dmLines, "\n"))
		}
		return strings.Join(out, "\n")
	}
	return help
}

// listRoutines lists the routines of the conversation linked here.
func (b *Bridge) listRoutines(ctx context.Context, channel string) string {
	roomID, err := b.Store.SlackRoom(ctx, channel)
	if err != nil || roomID == "" {
		return "This channel is not linked. Use `/bot link <room>` first."
	}
	rs, err := b.Store.Routines(ctx, roomID)
	if err != nil {
		return "Could not list routines."
	}
	if len(rs) == 0 {
		return "No routines here. Ask an agent (\"every weekday at 8, …\") or add one in the web app."
	}
	now := time.Now()
	lines := make([]string, len(rs))
	for i, r := range rs {
		state := "paused"
		if r.Enabled {
			state = "on"
			if next := dispatch.NextRuns(r, now, 1); len(next) > 0 {
				loc, _ := time.LoadLocation(r.TZ)
				if loc == nil {
					loc = time.UTC
				}
				state += ", next " + next[0].In(loc).Format("Mon 15:04")
			}
		}
		lines[i] = "• *" + r.Name + "*: " + dispatch.DescribeSchedule(r) + " (" + state + ")"
	}
	return strings.Join(lines, "\n")
}

// toggleRoutine pauses or resumes a routine of the linked conversation.
func (b *Bridge) toggleRoutine(ctx context.Context, channel, action, name string) string {
	if (action != "pause" && action != "resume") || name == "" {
		return "Usage: `/bot routine pause|resume <name>`"
	}
	roomID, err := b.Store.SlackRoom(ctx, channel)
	if err != nil || roomID == "" {
		return "This channel is not linked. Use `/bot link <room>` first."
	}
	rs, err := b.Store.Routines(ctx, roomID)
	if err != nil {
		return "Could not list routines."
	}
	for _, r := range rs {
		if !strings.EqualFold(r.Name, name) {
			continue
		}
		on := action == "resume"
		if _, err := b.Dispatcher.UpdateRoutine(ctx, r.ID, dispatch.RoutineInput{Enabled: &on}, time.Now()); err != nil {
			return "Could not " + action + " *" + r.Name + "*: " + err.Error()
		}
		if on {
			return "Resumed *" + r.Name + "*."
		}
		return "Paused *" + r.Name + "*."
	}
	return "No routine named *" + name + "* here. `/bot routines` lists them."
}

// linkDM links the channel to the owner's DM with the named agent, opening
// the DM if needed.
func (b *Bridge) linkDM(ctx context.Context, channel, name string) string {
	agents, err := b.Store.ListAgents(ctx)
	if err != nil {
		return "Could not list agents."
	}
	for _, a := range agents {
		if !strings.EqualFold(a.Name, name) {
			continue
		}
		if lib, _ := b.Store.GetMeta(ctx, dispatch.MetaLibrarian); lib == a.ID {
			return "*" + a.Name + "* is the librarian: it does system work and takes no direct messages."
		}
		if mail, _ := b.Store.GetMeta(ctx, dispatch.MetaMailAgent); mail == a.ID {
			return "*" + a.Name + "* is the mail agent: it only discusses emails in the mail app and takes no direct messages."
		}
		dm, err := b.Store.DM(ctx, a.ID)
		if err != nil {
			return "Could not open the direct message: " + err.Error()
		}
		if err := b.Store.LinkSlack(ctx, channel, dm.ID); err != nil {
			return "Could not link: " + err.Error()
		}
		return "Linked to your direct messages with *" + a.Name + "*. Everything you write here goes to " + a.Name + ", no @ needed."
	}
	return fmt.Sprintf("No agent named %q.", name)
}

func (b *Bridge) findRoom(ctx context.Context, name string) (store.Room, error) {
	rooms, err := b.Store.ListRooms(ctx)
	if err != nil {
		return store.Room{}, err
	}
	for _, r := range rooms {
		if r.IsDM() {
			continue // DMs are linked with @agent
		}
		if strings.EqualFold(r.Name, name) || r.ID == name {
			return r, nil
		}
	}
	return store.Room{}, fmt.Errorf("No room named %q. Try `/bot rooms`.", name)
}

// ---- Slack to room ----

type slackFile struct {
	Name     string `json:"name"`
	URL      string `json:"url_private_download"`
	Size     int64  `json:"size"`
	Mode     string `json:"mode"`
	External bool   `json:"is_external"`
}

type slackMessage struct {
	Type        string      `json:"type"`
	Subtype     string      `json:"subtype"`
	Channel     string      `json:"channel"`
	ChannelType string      `json:"channel_type"`
	User        string      `json:"user"`
	BotID       string      `json:"bot_id"`
	Text        string      `json:"text"`
	TS          string      `json:"ts"`
	Files       []slackFile `json:"files"`
}

func (b *Bridge) handleEvent(ctx context.Context, env Envelope) {
	var p struct {
		Event slackMessage `json:"event"`
	}
	if json.Unmarshal(env.Payload, &p) != nil {
		return
	}
	m := p.Event
	if m.Type != "message" || (m.Subtype != "" && m.Subtype != "file_share") || m.BotID != "" || m.User != b.OwnerID {
		return // edits, joins, bots (including our own posts) and other people
	}
	if b.duplicate(m.Channel + "|" + m.TS) {
		return // Slack redelivers events it thinks were missed
	}
	roomID, err := b.Store.SlackRoom(ctx, m.Channel)
	if errors.Is(err, store.ErrNotFound) && m.ChannelType == "im" {
		// A DM with the app goes to the default room until linked elsewhere.
		roomID, err = b.defaultRoom(ctx, m.Channel)
	}
	if errors.Is(err, store.ErrNotFound) {
		return // a channel nobody linked
	}
	if err != nil {
		b.Logger.Error("slack.room_lookup_failed", "error", err)
		return
	}
	body := FromSlack(m.Text)
	var saved []string
	for _, f := range m.Files {
		p, err := b.saveFile(ctx, roomID, f)
		if err != nil {
			b.Client.PostEphemeral(ctx, m.Channel, m.User, "Could not save "+f.Name+": "+err.Error())
			continue
		}
		saved = append(saved, p)
	}
	if len(saved) > 0 {
		// The prompt lists a message's files; the body stays the text.
		b.Dispatcher.NotifyFilesChanged(roomID)
	}
	if strings.TrimSpace(body) == "" && len(saved) == 0 {
		return
	}
	if _, err := b.Dispatcher.PostOwner(ctx, store.Message{RoomID: roomID, Body: body, Source: "slack", Files: saved}); err != nil {
		b.Logger.Error("slack.post_failed", "error", err)
	}
}

// DefaultRoomName is the room a DM with the app goes to until the owner
// links the DM to another room.
const DefaultRoomName = "Slack"

func (b *Bridge) defaultRoom(ctx context.Context, channel string) (string, error) {
	room, err := b.findRoom(ctx, DefaultRoomName)
	if err != nil {
		if room, err = b.Store.CreateRoom(ctx, DefaultRoomName); err != nil {
			return "", err
		}
	}
	if err := b.Store.LinkSlack(ctx, channel, room.ID); err != nil {
		return "", err
	}
	b.Client.PostMessage(ctx, Post{Channel: channel, Text: "This DM goes to the room *" + DefaultRoomName + "*. Add agents to it in the web app, or use `/bot link <room>` to pick another room."})
	return room.ID, nil
}

func (b *Bridge) duplicate(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if _, ok := b.seen[key]; ok {
		return true
	}
	b.seen[key] = now
	if len(b.seen) > 2000 {
		for k, t := range b.seen {
			if now.Sub(t) > time.Hour {
				delete(b.seen, k)
			}
		}
	}
	return false
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._ -]+`)

// saveFile stores a Slack upload under slack/ in the room files, without
// overwriting an earlier file of the same name.
func (b *Bridge) saveFile(ctx context.Context, roomID string, f slackFile) (string, error) {
	if f.URL == "" || f.External {
		return "", errors.New("only files uploaded to Slack can be saved")
	}
	if f.Size > files.MaxFileSize {
		return "", errors.New("the file is larger than 50 MB")
	}
	data, err := b.Client.Download(ctx, f.URL, files.MaxFileSize)
	if err != nil {
		return "", err
	}
	name := strings.TrimLeft(strings.TrimSpace(unsafeName.ReplaceAllString(f.Name, "_")), ".")
	if name == "" {
		name = "file"
	}
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	p := "slack/" + name
	for i := 2; ; i++ {
		rc, _, err := b.Files.Open(roomID, p)
		if err != nil {
			break
		}
		rc.Close()
		p = fmt.Sprintf("slack/%s-%d%s", base, i, ext)
	}
	if _, err := b.Files.Write(roomID, p, bytes.NewReader(data)); err != nil {
		return "", err
	}
	return p, nil
}

// ---- Room to Slack ----

func (b *Bridge) outbound(ctx context.Context) {
	for ctx.Err() == nil {
		frames, unsubscribe := b.Hub.Subscribe()
		b.drain(ctx, frames)
		unsubscribe()
	}
}

// drain handles hub frames until ctx ends or the hub drops this subscriber
// (it fell behind); the caller then subscribes again. Missed deltas are
// harmless: updates always send the message as stored.
func (b *Bridge) drain(ctx context.Context, frames <-chan hub.Frame) {
	for {
		select {
		case <-ctx.Done():
			return
		case f, ok := <-frames:
			if !ok {
				return
			}
			switch f.Type {
			case dispatch.EventMessageCreated:
				var m store.Message
				// A routine run, or a reply the agent may still pass on,
				// reaches Slack only once it is done, and only if it is
				// not quiet (see finish).
				if json.Unmarshal(f.JSON, &m) == nil && m.RoutineID == "" {
					if m.Quiet {
						b.mu.Lock()
						b.held[m.ID] = true
						b.mu.Unlock()
					} else {
						b.mirror(ctx, m)
					}
				}
			case dispatch.EventMessageDelta:
				var d struct {
					ID string `json:"id"`
				}
				if json.Unmarshal(f.JSON, &d) == nil {
					b.markDirty(d.ID)
				}
			case dispatch.EventMessageUpdated:
				var m store.Message
				if json.Unmarshal(f.JSON, &m) == nil {
					b.finish(ctx, m)
				}
			}
		}
	}
}

func (b *Bridge) markDirty(id string) {
	b.mu.Lock()
	b.dirty[id] = true
	b.mu.Unlock()
}

// mirror posts a new room message to the room's linked channels. Owner
// messages that came from Slack are already there.
func (b *Bridge) mirror(ctx context.Context, m store.Message) {
	if m.AuthorKind == "owner" && m.Source == "slack" {
		return
	}
	links, err := b.Store.SlackLinks(ctx, m.RoomID)
	if err != nil || len(links) == 0 {
		return
	}
	post := Post{Text: b.text(ctx, m)}
	if m.AuthorKind == "owner" {
		post.Username = "owner (web)"
	} else {
		post.Username = m.AuthorName
		if a, err := b.Store.GetAgent(ctx, m.AgentID); err == nil && a.Avatar != "" && !strings.HasPrefix(a.Avatar, "http") {
			post.Username = a.Avatar + " " + a.Name
		} else if err == nil && strings.HasPrefix(a.Avatar, "https://") {
			post.IconURL = a.Avatar
		}
	}
	for _, l := range links {
		post.Channel = l.ChannelID
		ts, err := b.Client.PostMessage(ctx, post)
		if err != nil {
			b.Logger.Warn("slack.post_failed", "channel", l.ChannelID, "error", err)
			continue
		}
		b.Store.SaveSlackPost(ctx, m.ID, l.ChannelID, ts)
	}
}

// text is a message as Slack shows it; a routine run's reply is headed by
// the routine's name.
func (b *Bridge) text(ctx context.Context, m store.Message) string {
	if m.RoutineID == "" {
		return Render(m)
	}
	name := "a routine"
	if r, err := b.Store.GetRoutine(ctx, m.RoutineID); err == nil {
		name = r.Name
	}
	return "⏰ _" + name + "_\n" + Render(m)
}

// finish sends the final text at once and shares the files the turn made.
// A reply held back until done (a routine run, an optional reply) is
// posted here, unless it ended quiet.
func (b *Bridge) finish(ctx context.Context, m store.Message) {
	ended := m.Status == store.StatusComplete || m.Status == store.StatusFailed
	b.mu.Lock()
	held := b.held[m.ID]
	if held && ended {
		delete(b.held, m.ID)
	}
	b.mu.Unlock()
	posts, err := b.Store.SlackPosts(ctx, m.ID)
	if err == nil && len(posts) == 0 && m.AuthorKind == "agent" && (m.RoutineID != "" || held) && ended && !m.Quiet {
		b.mirror(ctx, m)
		posts, err = b.Store.SlackPosts(ctx, m.ID)
	}
	if err != nil || len(posts) == 0 {
		return
	}
	b.mu.Lock()
	delete(b.dirty, m.ID)
	b.mu.Unlock()
	text := b.text(ctx, m)
	for _, p := range posts {
		if err := b.Client.UpdateMessage(ctx, p.ChannelID, p.TS, text); err != nil {
			b.Logger.Warn("slack.update_failed", "error", err)
			b.markDirty(m.ID) // retry on the next tick
		}
	}
	// Only an agent's files are shared; the owner's attachments are named
	// in the post (see Render).
	if m.Status != store.StatusComplete || m.AuthorKind != "agent" {
		return
	}
	// message.updated also fires for later changes (such as "Forget");
	// share a reply's files only once.
	b.mu.Lock()
	done := b.shared[m.ID]
	b.shared[m.ID] = true
	b.mu.Unlock()
	if done {
		return
	}
	for _, f := range m.Files {
		data, err := b.readFile(m.RoomID, f)
		if err != nil {
			continue // deleted by the turn, or too large to share
		}
		for _, p := range posts {
			if err := b.Client.UploadFile(ctx, p.ChannelID, path.Base(f), data); err != nil {
				b.Logger.Warn("slack.upload_failed", "file", f, "error", err)
			}
		}
	}
}

// maxShare keeps uploads of agent files modest.
const maxShare = 20 << 20

func (b *Bridge) readFile(roomID, p string) ([]byte, error) {
	rc, info, err := b.Files.Open(roomID, p)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	if info.Size > maxShare {
		return nil, errors.New("too large")
	}
	return io.ReadAll(rc)
}

// updater edits streaming messages in place, at most once per updateEvery.
func (b *Bridge) updater(ctx context.Context) {
	t := time.NewTicker(updateEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		b.mu.Lock()
		ids := make([]string, 0, len(b.dirty))
		for id := range b.dirty {
			ids = append(ids, id)
		}
		b.dirty = map[string]bool{}
		b.mu.Unlock()
		sort.Strings(ids)
		for _, id := range ids {
			m, err := b.Store.GetMessage(ctx, id)
			if err != nil {
				continue
			}
			posts, _ := b.Store.SlackPosts(ctx, id)
			for _, p := range posts {
				if err := b.Client.UpdateMessage(ctx, p.ChannelID, p.TS, b.text(ctx, m)); err != nil {
					b.Logger.Warn("slack.update_failed", "error", err)
				}
			}
		}
	}
}
