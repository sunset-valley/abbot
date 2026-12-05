package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/protocol"
)

// ErrNotFound reports a missing row.
var ErrNotFound = errors.New("not found")

// ErrConflict reports a uniqueness violation, such as a duplicate agent name.
var ErrConflict = errors.New("conflict")

func now() string { return formatTime(time.Now()) }

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func conflict(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrConflict
	}
	return err
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- Sessions ----

// CreateSession stores an owner session token (by hash) valid for ttl.
func (s *Store) CreateSession(ctx context.Context, token string, ttl time.Duration) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO sessions (token_hash, created_at, expires_at) VALUES (?, ?, ?)`,
		ids.Hash(token), now(), formatTime(time.Now().Add(ttl)))
	return err
}

// ValidSession reports whether token names an unexpired session.
func (s *Store) ValidSession(ctx context.Context, token string) (bool, error) {
	var expires string
	err := s.DB.QueryRowContext(ctx, `SELECT expires_at FROM sessions WHERE token_hash = ?`, ids.Hash(token)).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return time.Now().Before(parseTime(expires)), nil
}

// DeleteSession removes a session.
func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, ids.Hash(token))
	return err
}

// ---- Rooms ----

// Room kinds: an ordinary room, or the owner's direct messages with one agent.
const (
	KindRoom = "room"
	KindDM   = "dm"
)

// Room is a conversation: a room, or a DM (kind "dm") with AgentID set.
type Room struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	AgentID  string `json:"agent_id,omitempty"` // the DM's agent
	Archived bool   `json:"archived"`
	Memory   bool   `json:"memory"` // the librarian reads this room
	// Brief is the owner's statement of the room's goal and ground rules.
	Brief     string    `json:"brief"`
	CreatedAt time.Time `json:"created_at"`
	// Mail is set on a mail discussion: a DM about one email thread,
	// shown only in the mail app.
	Mail *RoomMail `json:"mail,omitempty"`
	// LastMessage is the newest message, set only by ListRooms.
	LastMessage *RoomPreview `json:"last_message,omitempty"`
}

// RoomMail is the email thread a mail discussion is about.
type RoomMail struct {
	ConnectionID string `json:"connection_id"`
	ThreadID     string `json:"thread_id"`
	// MessageID is the message the discussion was started from.
	MessageID string `json:"message_id"`
}

// RoomPreview is what a room list shows of a room's newest message.
type RoomPreview struct {
	Seq        int64     `json:"seq"`
	AuthorKind string    `json:"author_kind"`
	AuthorName string    `json:"author_name"`
	Body       string    `json:"body"` // the first 200 characters
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
}

// IsDM reports whether the room is a direct message, a mail discussion
// included.
func (r Room) IsDM() bool { return r.Kind == KindDM }

// IsMail reports whether the room is a mail discussion.
func (r Room) IsMail() bool { return r.Mail != nil }

// Label is how lists name the room: its name, or "DM with <agent>".
func (r Room) Label() string {
	if r.IsDM() {
		return "DM with " + r.Name
	}
	return r.Name
}

const roomColumns = `id, name, kind, COALESCE(agent_id, ''), archived, memory, brief, created_at,
	COALESCE(mail_connection_id, ''), mail_thread_id, mail_message_id`

func scanRoom(scan func(...any) error) (Room, error) {
	var r Room
	var created string
	var mail RoomMail
	if err := scan(&r.ID, &r.Name, &r.Kind, &r.AgentID, &r.Archived, &r.Memory, &r.Brief, &created,
		&mail.ConnectionID, &mail.ThreadID, &mail.MessageID); err != nil {
		return Room{}, notFound(err)
	}
	r.CreatedAt = parseTime(created)
	if mail.ThreadID != "" {
		r.Mail = &mail
	}
	return r, nil
}

// CreateRoom inserts a room.
func (s *Store) CreateRoom(ctx context.Context, name string) (Room, error) {
	r := Room{ID: ids.New("room"), Name: name, Kind: KindRoom, Memory: true, CreatedAt: time.Now().UTC()}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO rooms (id, name, created_at) VALUES (?, ?, ?)`, r.ID, r.Name, formatTime(r.CreatedAt))
	return r, err
}

// FindDM returns the agent's DM if it has been opened, or ErrNotFound.
func (s *Store) FindDM(ctx context.Context, agentID string) (Room, error) {
	return scanRoom(s.DB.QueryRowContext(ctx, `SELECT `+roomColumns+` FROM rooms WHERE kind = 'dm' AND mail_thread_id = '' AND agent_id = ?`, agentID).Scan)
}

// DM returns the agent's direct-message room, creating it (with the agent
// as its one member) the first time.
func (s *Store) DM(ctx context.Context, agentID string) (Room, error) {
	if r, err := s.FindDM(ctx, agentID); err == nil || !errors.Is(err, ErrNotFound) {
		return r, err
	}
	agent, err := s.GetAgent(ctx, agentID)
	if err != nil {
		return Room{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Room{}, err
	}
	defer tx.Rollback()
	id := ids.New("room")
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO rooms (id, name, kind, agent_id, created_at) VALUES (?, ?, 'dm', ?, ?)`,
		id, agent.Name, agent.ID, formatTime(time.Now().UTC()))
	if err != nil {
		return Room{}, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO room_agents (room_id, agent_id) VALUES (?, ?)`, id, agent.ID); err != nil {
			return Room{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Room{}, err
	}
	return s.FindDM(ctx, agentID)
}

// FindMailRoom returns the agent's discussion of an email thread if one was
// started, or ErrNotFound.
func (s *Store) FindMailRoom(ctx context.Context, agentID, connID, threadID string) (Room, error) {
	return scanRoom(s.DB.QueryRowContext(ctx, `SELECT `+roomColumns+` FROM rooms
		WHERE kind = 'dm' AND agent_id = ? AND mail_connection_id = ? AND mail_thread_id = ?`, agentID, connID, threadID).Scan)
}

// MailRooms lists the discussions of an email thread, one per agent.
func (s *Store) MailRooms(ctx context.Context, connID, threadID string) ([]Room, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+roomColumns+` FROM rooms
		WHERE kind = 'dm' AND mail_connection_id = ? AND mail_thread_id = ? ORDER BY created_at`, connID, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Room{}
	for rows.Next() {
		r, err := scanRoom(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MailRoomIDs lists the mail discussions of an agent (agentID set) or of a
// connection (connID set), so their deletion by cascade can be cleaned up.
func (s *Store) MailRoomIDs(ctx context.Context, agentID, connID string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM rooms WHERE mail_thread_id != ''
		AND (? = '' OR agent_id = ?) AND (? = '' OR mail_connection_id = ?)`, agentID, agentID, connID, connID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// MailRoom returns the agent's discussion of an email thread, creating it
// (a DM with the agent as its one member) the first time; messageID is the
// message it starts from, and brief what the agent is told about the email.
func (s *Store) MailRoom(ctx context.Context, agentID, connID, threadID, messageID, brief string) (Room, error) {
	if threadID == "" {
		return Room{}, errors.New("mail discussion needs a thread ID")
	}
	if r, err := s.FindMailRoom(ctx, agentID, connID, threadID); err == nil || !errors.Is(err, ErrNotFound) {
		return r, err
	}
	agent, err := s.GetAgent(ctx, agentID)
	if err != nil {
		return Room{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Room{}, err
	}
	defer tx.Rollback()
	id := ids.New("room")
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO rooms (id, name, kind, agent_id, mail_connection_id, mail_thread_id, mail_message_id, brief, created_at)
		VALUES (?, ?, 'dm', ?, ?, ?, ?, ?, ?)`, id, agent.Name, agent.ID, connID, threadID, messageID, brief, formatTime(time.Now().UTC()))
	if err != nil {
		return Room{}, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO room_agents (room_id, agent_id) VALUES (?, ?)`, id, agent.ID); err != nil {
			return Room{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Room{}, err
	}
	return s.FindMailRoom(ctx, agentID, connID, threadID)
}

// ListRooms returns all rooms and DMs, newest first, each with a preview
// of its newest message. Mail discussions are left out: the mail app lists
// them with their email.
func (s *Store) ListRooms(ctx context.Context) ([]Room, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+roomColumns+` FROM rooms WHERE mail_thread_id = '' ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Room{}
	for rows.Next() {
		r, err := scanRoom(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	previews, err := s.lastMessages(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if p, ok := previews[out[i].ID]; ok {
			out[i].LastMessage = &p
		}
	}
	return out, nil
}

// lastMessages returns each room's newest message, keyed by room id.
// Quiet routine runs ("nothing new") are left out, so they neither show as a
// conversation's preview nor move it up the list.
func (s *Store) lastMessages(ctx context.Context) (map[string]RoomPreview, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT m.room_id, m.seq, m.author_kind, m.author_name, substr(m.body, 1, 200), m.status, m.created_at
		FROM messages m JOIN (SELECT room_id, MAX(seq) AS seq FROM messages WHERE quiet = 0 GROUP BY room_id) last ON last.seq = m.seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]RoomPreview{}
	for rows.Next() {
		var roomID, created string
		var p RoomPreview
		if err := rows.Scan(&roomID, &p.Seq, &p.AuthorKind, &p.AuthorName, &p.Body, &p.Status, &created); err != nil {
			return nil, err
		}
		p.CreatedAt = parseTime(created)
		out[roomID] = p
	}
	return out, rows.Err()
}

// GetRoom returns one room.
func (s *Store) GetRoom(ctx context.Context, id string) (Room, error) {
	return scanRoom(s.DB.QueryRowContext(ctx, `SELECT `+roomColumns+` FROM rooms WHERE id = ?`, id).Scan)
}

// UpdateRoom changes a room's name, archived flag and brief.
func (s *Store) UpdateRoom(ctx context.Context, r Room) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE rooms SET name = ?, archived = ?, memory = ?, brief = ? WHERE id = ?`, r.Name, r.Archived, r.Memory, r.Brief, r.ID))
}

// DeleteRoom removes a room. Its messages, turns, notes, tasks, routines and
// wiki checkpoints go with it by cascade; wiki revisions do not reference
// rooms, so what the librarian already filed stays.
func (s *Store) DeleteRoom(ctx context.Context, id string) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM rooms WHERE id = ?`, id))
}

// ---- Computers ----

// ProviderStatus is what botd reports about one provider CLI.
type ProviderStatus = protocol.ProviderStatus

// Computer is a machine running botd.
type Computer struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Providers     []ProviderStatus `json:"providers"`
	DaemonVersion string           `json:"daemon_version"`
	CreatedAt     time.Time        `json:"created_at"`
	LastSeenAt    *time.Time       `json:"last_seen_at"`
}

// CreatePairingCode stores a single-use pairing code valid for ttl.
func (s *Store) CreatePairingCode(ctx context.Context, ttl time.Duration) (string, time.Time, error) {
	code := ids.Code(8)
	expires := time.Now().Add(ttl).UTC()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO pairing_codes (code, expires_at) VALUES (?, ?)`, code, formatTime(expires))
	return code, expires, err
}

// RedeemPairingCode consumes a code and creates a computer with a new token.
// It returns ErrNotFound for unknown or expired codes.
func (s *Store) RedeemPairingCode(ctx context.Context, code, name string) (Computer, string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Computer{}, "", err
	}
	defer tx.Rollback()
	var expires string
	if err := tx.QueryRowContext(ctx, `SELECT expires_at FROM pairing_codes WHERE code = ?`, strings.ToUpper(code)).Scan(&expires); err != nil {
		return Computer{}, "", notFound(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pairing_codes WHERE code = ?`, strings.ToUpper(code)); err != nil {
		return Computer{}, "", err
	}
	if time.Now().After(parseTime(expires)) {
		tx.Commit()
		return Computer{}, "", ErrNotFound
	}
	c := Computer{ID: ids.New("cmp"), Name: name, Providers: []ProviderStatus{}, CreatedAt: time.Now().UTC()}
	token := ids.Secret(32)
	if _, err := tx.ExecContext(ctx, `INSERT INTO computers (id, name, token_hash, created_at) VALUES (?, ?, ?, ?)`,
		c.ID, c.Name, ids.Hash(token), formatTime(c.CreatedAt)); err != nil {
		return Computer{}, "", err
	}
	return c, token, tx.Commit()
}

// ComputerByToken finds the computer a daemon token belongs to.
func (s *Store) ComputerByToken(ctx context.Context, token string) (Computer, error) {
	c, err := s.getComputer(ctx, `token_hash = ?`, ids.Hash(token))
	if err != ErrNotFound {
		return c, err
	}
	// A rotated token botd saved before the server heard back: promote it.
	c, err = s.getComputer(ctx, `next_token_hash = ?`, ids.Hash(token))
	if err == nil {
		err = s.CommitComputerToken(ctx, c.ID)
	}
	return c, err
}

// StageComputerToken records a new token for a computer, accepted alongside
// the current one until CommitComputerToken.
func (s *Store) StageComputerToken(ctx context.Context, id, token string) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE computers SET next_token_hash = ? WHERE id = ?`, ids.Hash(token), id))
}

// CommitComputerToken makes the staged token the only valid one.
func (s *Store) CommitComputerToken(ctx context.Context, id string) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE computers SET token_hash = next_token_hash, next_token_hash = NULL WHERE id = ? AND next_token_hash IS NOT NULL`, id))
}

// GetComputer returns one computer.
func (s *Store) GetComputer(ctx context.Context, id string) (Computer, error) {
	return s.getComputer(ctx, `id = ?`, id)
}

func (s *Store) getComputer(ctx context.Context, where string, arg any) (Computer, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, name, providers, daemon_version, created_at, last_seen_at FROM computers WHERE `+where, arg)
	return scanComputer(row.Scan)
}

func scanComputer(scan func(...any) error) (Computer, error) {
	var c Computer
	var providers, created string
	var lastSeen sql.NullString
	if err := scan(&c.ID, &c.Name, &providers, &c.DaemonVersion, &created, &lastSeen); err != nil {
		return Computer{}, notFound(err)
	}
	c.CreatedAt = parseTime(created)
	if lastSeen.Valid {
		t := parseTime(lastSeen.String)
		c.LastSeenAt = &t
	}
	if err := json.Unmarshal([]byte(providers), &c.Providers); err != nil || c.Providers == nil {
		c.Providers = []ProviderStatus{}
	}
	return c, nil
}

// ListComputers returns all computers, oldest first.
func (s *Store) ListComputers(ctx context.Context) ([]Computer, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, providers, daemon_version, created_at, last_seen_at FROM computers ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Computer{}
	for rows.Next() {
		c, err := scanComputer(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ReportComputer records what a connected daemon reported.
func (s *Store) ReportComputer(ctx context.Context, id, daemonVersion string, providers []ProviderStatus) error {
	if providers == nil {
		providers = []ProviderStatus{}
	}
	b, err := json.Marshal(providers)
	if err != nil {
		return err
	}
	return affected(s.DB.ExecContext(ctx, `UPDATE computers SET providers = ?, daemon_version = ?, last_seen_at = ? WHERE id = ?`,
		string(b), daemonVersion, now(), id))
}

// TouchComputer updates last_seen_at.
func (s *Store) TouchComputer(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE computers SET last_seen_at = ? WHERE id = ?`, now(), id)
	return err
}

// RenameComputer changes a computer's display name.
func (s *Store) RenameComputer(ctx context.Context, id, name string) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE computers SET name = ? WHERE id = ?`, name, id))
}

// DeleteComputer removes a computer, its token and its agents (with their
// memory).
func (s *Store) DeleteComputer(ctx context.Context, id string) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM wiki_revisions WHERE scope IN (SELECT 'agent:' || id FROM agents WHERE computer_id = ?)`, id); err != nil {
		return err
	}
	return affected(s.DB.ExecContext(ctx, `DELETE FROM computers WHERE id = ?`, id))
}

// ---- Agents ----

// Agent is a persona bound to one provider on one computer.
type Agent struct {
	ID           string `json:"id"`
	ComputerID   string `json:"computer_id"`
	Name         string `json:"name"`
	Avatar       string `json:"avatar"`
	Color        string `json:"color"` // #rrggbb, or empty for a derived one
	SystemPrompt string `json:"system_prompt"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	// Effort is the reasoning effort (low, medium, high, max); empty leaves
	// the provider's default.
	Effort    string    `json:"effort"`
	CreatedAt time.Time `json:"created_at"`
}

const agentColumns = `id, computer_id, name, avatar, color, system_prompt, provider, model, effort, created_at`

func scanAgent(scan func(...any) error) (Agent, error) {
	var a Agent
	var created string
	if err := scan(&a.ID, &a.ComputerID, &a.Name, &a.Avatar, &a.Color, &a.SystemPrompt, &a.Provider, &a.Model, &a.Effort, &created); err != nil {
		return Agent{}, notFound(err)
	}
	a.CreatedAt = parseTime(created)
	return a, nil
}

// CreateAgent inserts an agent; a duplicate name returns ErrConflict.
func (s *Store) CreateAgent(ctx context.Context, a Agent) (Agent, error) {
	a.ID = ids.New("agt")
	a.CreatedAt = time.Now().UTC()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO agents (`+agentColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ComputerID, a.Name, a.Avatar, a.Color, a.SystemPrompt, a.Provider, a.Model, a.Effort, formatTime(a.CreatedAt))
	return a, conflict(err)
}

// UpdateAgent saves an agent's editable fields.
func (s *Store) UpdateAgent(ctx context.Context, a Agent) error {
	err := affected(s.DB.ExecContext(ctx, `UPDATE agents SET name = ?, avatar = ?, color = ?, system_prompt = ?, provider = ?, model = ?, effort = ? WHERE id = ?`,
		a.Name, a.Avatar, a.Color, a.SystemPrompt, a.Provider, a.Model, a.Effort, a.ID))
	if err != nil {
		return conflict(err)
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE rooms SET name = ? WHERE kind = 'dm' AND agent_id = ?`, a.Name, a.ID)
	return err
}

// DeleteAgent removes an agent, its DM and its memory; its messages in
// rooms stay.
func (s *Store) DeleteAgent(ctx context.Context, id string) error {
	if err := affected(s.DB.ExecContext(ctx, `DELETE FROM agents WHERE id = ?`, id)); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM wiki_revisions WHERE scope = ?`, AgentScope(id))
	return err
}

// GetAgent returns one agent.
func (s *Store) GetAgent(ctx context.Context, id string) (Agent, error) {
	return scanAgent(s.DB.QueryRowContext(ctx, `SELECT `+agentColumns+` FROM agents WHERE id = ?`, id).Scan)
}

// ListAgents returns all agents by name.
func (s *Store) ListAgents(ctx context.Context) ([]Agent, error) {
	return s.queryAgents(ctx, `SELECT `+agentColumns+` FROM agents ORDER BY name`)
}

// RoomAgents returns the agents in a room by name.
func (s *Store) RoomAgents(ctx context.Context, roomID string) ([]Agent, error) {
	return s.queryAgents(ctx, `SELECT `+prefixed("a.", agentColumns)+` FROM agents a JOIN room_agents ra ON ra.agent_id = a.id WHERE ra.room_id = ? ORDER BY a.name`, roomID)
}

// AgentRoomCount is how many rooms, not counting its DM, the agent is in.
func (s *Store) AgentRoomCount(ctx context.Context, agentID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM room_agents ra JOIN rooms r ON r.id = ra.room_id WHERE ra.agent_id = ? AND r.kind = 'room'`, agentID).Scan(&n)
	return n, err
}

func prefixed(p, cols string) string {
	parts := strings.Split(cols, ", ")
	for i := range parts {
		parts[i] = p + parts[i]
	}
	return strings.Join(parts, ", ")
}

func (s *Store) queryAgents(ctx context.Context, q string, args ...any) ([]Agent, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Agent{}
	for rows.Next() {
		a, err := scanAgent(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AddRoomAgent puts an agent in a room; adding twice is a no-op.
func (s *Store) AddRoomAgent(ctx context.Context, roomID, agentID string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO room_agents (room_id, agent_id) VALUES (?, ?)`, roomID, agentID)
	return err
}

// RemoveRoomAgent takes an agent out of a room.
func (s *Store) RemoveRoomAgent(ctx context.Context, roomID, agentID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM room_agents WHERE room_id = ? AND agent_id = ?`, roomID, agentID)
	return err
}

// ---- Messages ----

// Message statuses.
const (
	StatusComplete  = "complete"
	StatusStreaming = "streaming"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// Message is one chat message.
type Message struct {
	Seq        int64    `json:"seq"`
	ID         string   `json:"id"`
	RoomID     string   `json:"room_id"`
	AuthorKind string   `json:"author_kind"`
	AgentID    string   `json:"agent_id,omitempty"`
	AuthorName string   `json:"author_name"`
	Body       string   `json:"body"`
	Status     string   `json:"status"`
	Error      string   `json:"error,omitempty"`
	TurnID     string   `json:"turn_id,omitempty"`
	Files      []string `json:"files"`
	Cards      []Card   `json:"cards"`
	Source     string   `json:"source"` // web or slack, for owner messages
	Memory     bool     `json:"memory"` // false: the librarian skips it
	// RoutineID marks a routine run's trigger (a system message named after
	// the routine, holding its prompt) and reply. Quiet runs found nothing new: the web app hides them,
	// and they are left out of notifications, Slack and agents' history.
	RoutineID string    `json:"routine_id,omitempty"`
	Quiet     bool      `json:"quiet,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// IsRoutineTrigger reports the message that starts a routine run.
func (m Message) IsRoutineTrigger() bool { return m.AuthorKind == "system" && m.RoutineID != "" }

const messageColumns = `seq, id, room_id, author_kind, COALESCE(agent_id, ''), author_name, body, status, error, COALESCE(turn_id, ''), files, cards, source, memory, COALESCE(routine_id, ''), quiet, created_at, updated_at`

func scanMessage(scan func(...any) error) (Message, error) {
	var m Message
	var files, cards, created, updated string
	if err := scan(&m.Seq, &m.ID, &m.RoomID, &m.AuthorKind, &m.AgentID, &m.AuthorName, &m.Body, &m.Status, &m.Error, &m.TurnID, &files, &cards, &m.Source, &m.Memory, &m.RoutineID, &m.Quiet, &created, &updated); err != nil {
		return Message{}, notFound(err)
	}
	m.CreatedAt, m.UpdatedAt = parseTime(created), parseTime(updated)
	if json.Unmarshal([]byte(files), &m.Files) != nil || m.Files == nil {
		m.Files = []string{}
	}
	if json.Unmarshal([]byte(cards), &m.Cards) != nil || m.Cards == nil {
		m.Cards = []Card{}
	}
	return m, nil
}

// SetMessageFiles records the files a turn changed.
func (s *Store) SetMessageFiles(ctx context.Context, id string, files []string) error {
	if files == nil {
		files = []string{}
	}
	b, err := json.Marshal(files)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE messages SET files = ? WHERE id = ?`, string(b), id)
	return err
}

// ComputerInRoom reports whether any agent of the computer is in the room;
// only then may its daemon read and write the room's files.
func (s *Store) ComputerInRoom(ctx context.Context, computerID, roomID string) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM room_agents ra JOIN agents a ON a.id = ra.agent_id WHERE a.computer_id = ? AND ra.room_id = ?`, computerID, roomID).Scan(&n)
	return n > 0, err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// InsertMessage stores a message and fills in ID, Seq and times. The
// librarian reads it unless it belongs to a routine (see
// InsertRoutineMessage).
func (s *Store) InsertMessage(ctx context.Context, m Message) (Message, error) {
	return s.insertMessage(ctx, m, true)
}

// InsertRoutineMessage stores a routine run's trigger or reply; the
// librarian reads it only when the routine's "Remember" is on.
func (s *Store) InsertRoutineMessage(ctx context.Context, m Message, remember bool) (Message, error) {
	return s.insertMessage(ctx, m, remember)
}

func (s *Store) insertMessage(ctx context.Context, m Message, memory bool) (Message, error) {
	m.ID = ids.New("msg")
	if m.Files == nil {
		m.Files = []string{}
	}
	m.Cards = []Card{}
	if m.Source == "" {
		m.Source = "web"
	}
	m.Memory = memory
	files, _ := json.Marshal(m.Files)
	m.CreatedAt = time.Now().UTC()
	m.UpdatedAt = m.CreatedAt
	res, err := s.DB.ExecContext(ctx, `INSERT INTO messages (id, room_id, author_kind, agent_id, author_name, body, status, error, turn_id, files, source, memory, routine_id, quiet, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.RoomID, m.AuthorKind, nullable(m.AgentID), m.AuthorName, m.Body, m.Status, m.Error, nullable(m.TurnID), string(files), m.Source, m.Memory, nullable(m.RoutineID), m.Quiet, formatTime(m.CreatedAt), formatTime(m.UpdatedAt))
	if err != nil {
		return Message{}, err
	}
	m.Seq, err = res.LastInsertId()
	return m, err
}

// AppendMessageBody appends streamed text to a message.
func (s *Store) AppendMessageBody(ctx context.Context, id, delta string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE messages SET body = body || ?, updated_at = ? WHERE id = ?`, delta, now(), id)
	return err
}

// SetMessageQuiet marks a message as quiet: a routine run that found
// nothing, or a reply an agent chose not to give. Quiet messages are hidden
// in the room and left out of agents' history.
func (s *Store) SetMessageQuiet(ctx context.Context, id string) error {
	return s.SetMessageQuietTo(ctx, id, true)
}

// SetMessageQuietTo sets whether a message is quiet (see SetMessageQuiet).
func (s *Store) SetMessageQuietTo(ctx context.Context, id string, quiet bool) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE messages SET quiet = ? WHERE id = ?`, quiet, id))
}

// FinishMessage sets a message's final status and error, and, when body is
// non-nil, replaces its body.
func (s *Store) FinishMessage(ctx context.Context, id, status, errText string, body *string) (Message, error) {
	if body != nil {
		if _, err := s.DB.ExecContext(ctx, `UPDATE messages SET body = ? WHERE id = ?`, *body, id); err != nil {
			return Message{}, err
		}
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE messages SET status = ?, error = ?, updated_at = ? WHERE id = ?`, status, errText, now(), id); err != nil {
		return Message{}, err
	}
	return s.GetMessage(ctx, id)
}

// GetMessage returns one message.
func (s *Store) GetMessage(ctx context.Context, id string) (Message, error) {
	return scanMessage(s.DB.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id = ?`, id).Scan)
}

// ListMessages returns up to limit messages before seq beforeSeq (0 means
// latest), in ascending order.
func (s *Store) ListMessages(ctx context.Context, roomID string, beforeSeq int64, limit int) ([]Message, error) {
	if beforeSeq <= 0 {
		beforeSeq = 1<<62 - 1
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE room_id = ? AND seq < ? ORDER BY seq DESC LIMIT ?`, roomID, beforeSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// MessagesAfter returns completed messages in a room with seq > afterSeq, in
// ascending order, capped at the newest limit.
func (s *Store) MessagesAfter(ctx context.Context, roomID string, afterSeq int64, limit int) ([]Message, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE room_id = ? AND seq > ? AND status = 'complete' AND quiet = 0 ORDER BY seq DESC LIMIT ?`, roomID, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// ---- Agent state and turns ----

// AgentRoomState is what an agent has seen in a room.
type AgentRoomState struct {
	ProviderSession string
	LastSeenSeq     int64
	// Summary is what the agent wrote of its last session before it was
	// compacted; a new session starts from it. SaveAgentRoomState leaves it
	// alone: set it with SetAgentRoomSummary.
	Summary string
}

// GetAgentRoomState returns the state, or the zero value if none.
func (s *Store) GetAgentRoomState(ctx context.Context, agentID, roomID string) (AgentRoomState, error) {
	var st AgentRoomState
	err := s.DB.QueryRowContext(ctx, `SELECT provider_session, last_seen_seq, summary FROM agent_room_state WHERE agent_id = ? AND room_id = ?`, agentID, roomID).
		Scan(&st.ProviderSession, &st.LastSeenSeq, &st.Summary)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentRoomState{}, nil
	}
	return st, err
}

// SaveAgentRoomState upserts the state.
// LastTurnUsage returns the provider usage of the agent's latest finished
// reply in the room, or nil if it has none.
func (s *Store) LastTurnUsage(ctx context.Context, agentID, roomID string) (json.RawMessage, time.Time, error) {
	var usage, finished string
	err := s.DB.QueryRowContext(ctx, `SELECT usage, COALESCE(finished_at, created_at) FROM turns
		WHERE agent_id = ? AND room_id = ? AND status = 'complete' ORDER BY created_at DESC LIMIT 1`, agentID, roomID).Scan(&usage, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, nil
	}
	return json.RawMessage(usage), parseTime(finished), err
}

// CountMessagesAfter counts complete messages in the room after seq, leaving
// out quiet routine runs (as MessagesAfter does) and the agent's own when
// agentID is set.
func (s *Store) CountMessagesAfter(ctx context.Context, roomID string, afterSeq int64, agentID string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE room_id = ? AND seq > ? AND status = 'complete' AND quiet = 0
		AND (? = '' OR COALESCE(agent_id, '') != ?)`, roomID, afterSeq, agentID, agentID).Scan(&n)
	return n, err
}

func (s *Store) SaveAgentRoomState(ctx context.Context, agentID, roomID string, st AgentRoomState) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO agent_room_state (agent_id, room_id, provider_session, last_seen_seq) VALUES (?, ?, ?, ?)
		ON CONFLICT (agent_id, room_id) DO UPDATE SET provider_session = excluded.provider_session, last_seen_seq = excluded.last_seen_seq`,
		agentID, roomID, st.ProviderSession, st.LastSeenSeq)
	return err
}

// SetAgentRoomSummary stores the summary a new session starts from.
func (s *Store) SetAgentRoomSummary(ctx context.Context, agentID, roomID, summary string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO agent_room_state (agent_id, room_id, summary) VALUES (?, ?, ?)
		ON CONFLICT (agent_id, room_id) DO UPDATE SET summary = excluded.summary`,
		agentID, roomID, summary)
	return err
}

// CreateTurn records a running turn on a model (empty for the provider's
// default).
func (s *Store) CreateTurn(ctx context.Context, id, roomID, agentID, messageID, model string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO turns (id, room_id, agent_id, message_id, model, status, created_at) VALUES (?, ?, ?, ?, ?, 'running', ?)`,
		id, roomID, agentID, messageID, model, now())
	return err
}

// FinishTurn records a turn's outcome and usage.
func (s *Store) FinishTurn(ctx context.Context, id, status string, usage json.RawMessage) error {
	if len(usage) == 0 {
		usage = json.RawMessage(`{}`)
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE turns SET status = ?, usage = ?, finished_at = ? WHERE id = ?`, status, string(usage), now(), id)
	return err
}

// FailInterruptedTurns marks turns and messages still running from a
// previous server process as failed; their daemons lost the connection.
func (s *Store) FailInterruptedTurns(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE messages SET status = 'failed', error = 'The server restarted during this reply.', updated_at = ? WHERE status = 'streaming'`, now()); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE turns SET status = 'failed', finished_at = ? WHERE status = 'running'`, now()); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE wiki_jobs SET status = 'failed', error = 'The server restarted during this job.', finished_at = ? WHERE status = 'running'`, now())
	return err
}

// MessagesFrom returns up to limit complete messages after afterSeq, oldest
// first: the next batch for the librarian.
func (s *Store) MessagesFrom(ctx context.Context, roomID string, afterSeq int64, limit int) ([]Message, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE room_id = ? AND seq > ? AND status = 'complete' ORDER BY seq LIMIT ?`, roomID, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
