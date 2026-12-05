package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MailKeep is how long cached mail is kept, counted from when Gmail
// received it.
const MailKeep = 700 * 24 * time.Hour

// mailTime is a fixed-width UTC time, so received_at sorts and compares as
// text.
const mailTime = "2006-01-02T15:04:05.000Z"

// Card kinds.
const (
	CardGmail    = "gmail"
	CardChoice   = "choice"
	CardApproval = "approval"
	CardRoutine  = "routine"
	CardTodo     = "todo"
)

// Card is a card an agent attached to its message: a mail card (gmail) or a
// card of questions for the owner (choice).
//
// A mail card's items are a snapshot taken when it was shown, so the card
// stays readable after the mail leaves the cache; live state (unread,
// starred) comes from the cache.
type Card struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"`
	ConnectionID string     `json:"connection_id,omitempty"`
	Account      string     `json:"account,omitempty"`
	Title        string     `json:"title,omitempty"`
	Items        []CardItem `json:"items,omitempty"`
	// A choice card's questions, and the owner's answers once given, one
	// per question.
	Questions  []CardQuestion `json:"questions,omitempty"`
	Answers    []CardAnswer   `json:"answers,omitempty"`
	AnsweredAt *time.Time     `json:"answered_at,omitempty"`
	// An approval card's write: a connection's tool call the server holds
	// until the owner approves it (it then runs) or rejects it.
	Tool      string          `json:"tool,omitempty"`
	Args      json.RawMessage `json:"args,omitempty"`
	Summary   string          `json:"summary,omitempty"`
	Status    string          `json:"status,omitempty"`
	Result    string          `json:"result,omitempty"`
	Note      string          `json:"note,omitempty"` // the owner's reason for rejecting
	DecidedAt *time.Time      `json:"decided_at,omitempty"`
	// A routine card: a snapshot of the routine an agent created, shown on
	// the system message that announces it. Title is its name and Summary
	// its prompt.
	RoutineID string     `json:"routine_id,omitempty"`
	AgentID   string     `json:"agent_id,omitempty"`
	Cron      string     `json:"cron,omitempty"`
	At        *time.Time `json:"at,omitempty"`
	TZ        string     `json:"tz,omitempty"`
	// A to-do card: the to-do an agent added for the owner, with Title and
	// Summary (its detail) as they were when added. Its status lives in
	// the todos table.
	TodoID string `json:"todo_id,omitempty"`
}

// CardItem is one message on a mail card.
type CardItem struct {
	ID         string    `json:"id"`
	ThreadID   string    `json:"thread_id"`
	From       string    `json:"from"`
	Subject    string    `json:"subject"`
	ReceivedAt time.Time `json:"received_at"`
	Important  bool      `json:"important"`
	Summary    string    `json:"summary"`
}

// Text is the card as plain text, for Slack and agents' history.
func (c Card) Text() string {
	switch c.Kind {
	case CardChoice:
		return c.choiceText()
	case CardApproval:
		return c.approvalText()
	case CardRoutine:
		return "" // the message's own line already says it
	case CardTodo:
		return "[To-do for the owner] " + c.Title
	}
	var b strings.Builder
	title := c.Title
	if title == "" {
		title = "Mail"
	}
	fmt.Fprintf(&b, "[%s · %s · %d messages]", title, c.Account, len(c.Items))
	for _, it := range c.Items {
		b.WriteString("\n• ")
		if it.Important {
			b.WriteString("(important) ")
		}
		b.WriteString(it.From + " — " + it.Subject)
		if it.Summary != "" {
			b.WriteString(" — " + it.Summary)
		}
	}
	return b.String()
}

// HasCard reports whether the message holds a card of that kind.
func (m Message) HasCard(kind string) bool {
	for _, c := range m.Cards {
		if c.Kind == kind {
			return true
		}
	}
	return false
}

// CardsText is the message's cards as plain text, or "".
func (m Message) CardsText() string {
	var parts []string
	for _, c := range m.Cards {
		if t := c.Text(); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n\n")
}

// AddMessageCard attaches a card to a message and returns the message.
func (s *Store) AddMessageCard(ctx context.Context, id string, c Card) (Message, error) {
	return s.editCards(ctx, id, func(cards []Card) ([]Card, error) {
		return append(cards, c), nil
	})
}

// MailAttachment names a file attached to a cached message.
type MailAttachment struct {
	Filename string `json:"filename"`
	MimeType string `json:"mime_type"`
	Size     int    `json:"size"`
}

// MailMessage is one cached Gmail message.
type MailMessage struct {
	ConnectionID string
	ID           string
	ThreadID     string
	ReceivedAt   time.Time
	From         string
	To           string
	Cc           string
	Subject      string
	Snippet      string
	Labels       []string
	HasBody      bool
	BodyText     string
	BodyHTML     string
	Attachments  []MailAttachment
	Important    *bool // an agent's judgement; nil until one judged it
	Summary      string
	JudgedBy     string
	JudgedAt     time.Time
	FetchedAt    time.Time
}

// HasLabel reports whether the message carries a label.
func (m MailMessage) HasLabel(id string) bool {
	for _, l := range m.Labels {
		if l == id {
			return true
		}
	}
	return false
}

const mailColumns = `connection_id, id, thread_id, received_at, sender, recipients, cc, subject, snippet, labels,
	has_body, body_text, body_html, attachments, important, summary, judged_by, judged_at, fetched_at`

func scanMail(scan func(...any) error) (MailMessage, error) {
	var m MailMessage
	var received, labels, atts, judged, fetched string
	var important sql.NullBool
	if err := scan(&m.ConnectionID, &m.ID, &m.ThreadID, &received, &m.From, &m.To, &m.Cc, &m.Subject, &m.Snippet, &labels,
		&m.HasBody, &m.BodyText, &m.BodyHTML, &atts, &important, &m.Summary, &m.JudgedBy, &judged, &fetched); err != nil {
		return MailMessage{}, notFound(err)
	}
	m.ReceivedAt, m.JudgedAt, m.FetchedAt = parseTime(received), parseTime(judged), parseTime(fetched)
	json.Unmarshal([]byte(labels), &m.Labels)
	json.Unmarshal([]byte(atts), &m.Attachments)
	if important.Valid {
		v := important.Bool
		m.Important = &v
	}
	return m, nil
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	if string(b) == "null" {
		return "[]"
	}
	return string(b)
}

// SaveMail caches a message's headers and labels, and its body when HasBody
// is set. What agents worked out about it is kept, and a cached body is
// never replaced by an empty one.
func (s *Store) SaveMail(ctx context.Context, m MailMessage) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO gmail_messages (connection_id, id, thread_id, received_at, sender, recipients, cc, subject, snippet, labels,
			has_body, body_text, body_html, attachments, fetched_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (connection_id, id) DO UPDATE SET labels = excluded.labels, thread_id = excluded.thread_id,
			has_body = MAX(has_body, excluded.has_body),
			body_text = CASE WHEN excluded.has_body THEN excluded.body_text ELSE body_text END,
			body_html = CASE WHEN excluded.has_body THEN excluded.body_html ELSE body_html END,
			attachments = CASE WHEN excluded.has_body THEN excluded.attachments ELSE attachments END`,
		m.ConnectionID, m.ID, m.ThreadID, m.ReceivedAt.UTC().Format(mailTime), m.From, m.To, m.Cc, m.Subject, m.Snippet, jsonText(m.Labels),
		m.HasBody, m.BodyText, m.BodyHTML, jsonText(m.Attachments), now())
	return err
}

// GetMail returns one cached message.
func (s *Store) GetMail(ctx context.Context, connID, id string) (MailMessage, error) {
	return scanMail(s.DB.QueryRowContext(ctx, `SELECT `+mailColumns+` FROM gmail_messages WHERE connection_id = ? AND id = ?`, connID, id).Scan)
}

// MailByID returns the cached messages among ids, by ID.
func (s *Store) MailByID(ctx context.Context, connID string, ids []string) (map[string]MailMessage, error) {
	out := map[string]MailMessage{}
	for start := 0; start < len(ids); start += 500 {
		chunk := ids[start:min(start+500, len(ids))]
		args := []any{connID}
		for _, id := range chunk {
			args = append(args, id)
		}
		rows, err := s.DB.QueryContext(ctx, `SELECT `+mailColumns+` FROM gmail_messages WHERE connection_id = ? AND id IN (`+
			strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			m, err := scanMail(rows.Scan)
			if err != nil {
				rows.Close()
				return nil, err
			}
			out[m.ID] = m
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RecentMailIDs returns the IDs of cached messages received since a time,
// newest first, at most limit.
func (s *Store) RecentMailIDs(ctx context.Context, connID string, since time.Time, limit int) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM gmail_messages WHERE connection_id = ? AND received_at >= ? ORDER BY received_at DESC LIMIT ?`,
		connID, since.UTC().Format(mailTime), limit)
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

// SetMailLabels replaces the labels of a cached message; an uncached one
// is ignored.
func (s *Store) SetMailLabels(ctx context.Context, connID, id string, labels []string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE gmail_messages SET labels = ? WHERE connection_id = ? AND id = ?`, jsonText(labels), connID, id)
	return err
}

// ChangeMailLabels adds and removes labels on cached messages.
func (s *Store) ChangeMailLabels(ctx context.Context, connID string, ids, add, remove []string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		var labels string
		err := tx.QueryRowContext(ctx, `SELECT labels FROM gmail_messages WHERE connection_id = ? AND id = ?`, connID, id).Scan(&labels)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		var list []string
		json.Unmarshal([]byte(labels), &list)
		var out []string
		for _, l := range list {
			if !containsString(remove, l) && !containsString(add, l) {
				out = append(out, l)
			}
		}
		out = append(out, add...)
		if _, err := tx.ExecContext(ctx, `UPDATE gmail_messages SET labels = ? WHERE connection_id = ? AND id = ?`, jsonText(out), connID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// DeleteMail drops messages from the cache (Gmail deleted them).
func (s *Store) DeleteMail(ctx context.Context, connID string, ids []string) error {
	for _, id := range ids {
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM gmail_messages WHERE connection_id = ? AND id = ?`, connID, id); err != nil {
			return err
		}
	}
	return nil
}

// JudgeMail records an agent's judgement of a cached message.
func (s *Store) JudgeMail(ctx context.Context, connID, id string, important bool, summary, agent string) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE gmail_messages SET important = ?, summary = ?, judged_by = ?, judged_at = ? WHERE connection_id = ? AND id = ?`,
		important, summary, agent, now(), connID, id))
}

// PruneMail deletes cached mail received before a time and returns how
// many messages went.
func (s *Store) PruneMail(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM gmail_messages WHERE received_at < ?`, before.UTC().Format(mailTime))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MailSync is where label syncing left off for a connection.
type MailSync struct {
	HistoryID string
	SyncedAt  time.Time
}

// GetMailSync returns a connection's sync state.
func (s *Store) GetMailSync(ctx context.Context, connID string) (MailSync, error) {
	var st MailSync
	var synced string
	err := s.DB.QueryRowContext(ctx, `SELECT history_id, synced_at FROM connections WHERE id = ?`, connID).Scan(&st.HistoryID, &synced)
	if err != nil {
		return MailSync{}, notFound(err)
	}
	st.SyncedAt = parseTime(synced)
	return st, nil
}

// SetMailSync records where label syncing left off.
func (s *Store) SetMailSync(ctx context.Context, connID string, st MailSync) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE connections SET history_id = ?, synced_at = ? WHERE id = ?`, st.HistoryID, formatTime(st.SyncedAt), connID))
}

// inboxColumns are mailColumns without the bodies, for lists.
const inboxColumns = `connection_id, id, thread_id, received_at, sender, recipients, cc, subject, snippet, labels,
	has_body, '', '', attachments, important, summary, judged_by, judged_at, fetched_at`

// inboxWhere matches cached messages labeled INBOX (labels is a JSON array).
const inboxWhere = `labels LIKE '%"INBOX"%'`

// unreadWhere matches cached messages labeled UNREAD.
const unreadWhere = `labels LIKE '%"UNREAD"%'`

// InboxMail returns cached inbox messages received before a time (any
// time when zero), newest first, at most limit, without their bodies. An
// empty connID means every connection; unreadOnly keeps only unread ones.
func (s *Store) InboxMail(ctx context.Context, connID string, before time.Time, limit int, unreadOnly bool) ([]MailMessage, error) {
	q := `SELECT ` + inboxColumns + ` FROM gmail_messages WHERE ` + inboxWhere
	if unreadOnly {
		q += ` AND ` + unreadWhere
	}
	var args []any
	if connID != "" {
		q += ` AND connection_id = ?`
		args = append(args, connID)
	}
	if !before.IsZero() {
		q += ` AND received_at < ?`
		args = append(args, before.UTC().Format(mailTime))
	}
	q += ` ORDER BY received_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MailMessage{}
	for rows.Next() {
		m, err := scanMail(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// InboxUnread counts unread cached inbox messages by connection.
func (s *Store) InboxUnread(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT connection_id, COUNT(*) FROM gmail_messages WHERE `+inboxWhere+
		` AND `+unreadWhere+` GROUP BY connection_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// MailPoll is where the inbox poll left off for a connection.
type MailPoll struct {
	Mark     time.Time // received time of the newest inbox message seen; zero before the first poll
	PolledAt time.Time
}

// GetMailPoll returns a connection's inbox poll state.
func (s *Store) GetMailPoll(ctx context.Context, connID string) (MailPoll, error) {
	var mark, polled string
	err := s.DB.QueryRowContext(ctx, `SELECT mail_mark, polled_at FROM connections WHERE id = ?`, connID).Scan(&mark, &polled)
	if err != nil {
		return MailPoll{}, notFound(err)
	}
	return MailPoll{Mark: parseTime(mark), PolledAt: parseTime(polled)}, nil
}

// SetMailPoll records where the inbox poll left off.
func (s *Store) SetMailPoll(ctx context.Context, connID string, p MailPoll) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE connections SET mail_mark = ?, polled_at = ? WHERE id = ?`,
		optFormat(p.Mark), optFormat(p.PolledAt), connID))
}
