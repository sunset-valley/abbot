package store

import (
	"context"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/ids"
)

// Note is one entry in a room's notes: a decision, finding or status worth
// keeping for the whole room.
type Note struct {
	ID         string    `json:"id"`
	RoomID     string    `json:"room_id"`
	AuthorKind string    `json:"author_kind"` // owner or agent
	AgentID    string    `json:"agent_id,omitempty"`
	AuthorName string    `json:"author_name"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

const noteColumns = `id, room_id, author_kind, COALESCE(agent_id, ''), author_name, body, created_at, updated_at`

func scanNote(scan func(...any) error) (Note, error) {
	var n Note
	var created, updated string
	if err := scan(&n.ID, &n.RoomID, &n.AuthorKind, &n.AgentID, &n.AuthorName, &n.Body, &created, &updated); err != nil {
		return Note{}, notFound(err)
	}
	n.CreatedAt, n.UpdatedAt = parseTime(created), parseTime(updated)
	return n, nil
}

// AddNote saves a new note.
func (s *Store) AddNote(ctx context.Context, n Note) (Note, error) {
	n.ID = ids.New("note")
	n.CreatedAt = time.Now().UTC()
	n.UpdatedAt = n.CreatedAt
	_, err := s.DB.ExecContext(ctx, `INSERT INTO room_notes (id, room_id, author_kind, agent_id, author_name, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.RoomID, n.AuthorKind, nullable(n.AgentID), n.AuthorName, n.Body, formatTime(n.CreatedAt), formatTime(n.UpdatedAt))
	return n, err
}

// RoomNotes lists a room's notes, oldest first.
func (s *Store) RoomNotes(ctx context.Context, roomID string) ([]Note, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+noteColumns+` FROM room_notes WHERE room_id = ? ORDER BY created_at, id`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		n, err := scanNote(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// GetNote returns one note of a room.
func (s *Store) GetNote(ctx context.Context, roomID, id string) (Note, error) {
	return scanNote(s.DB.QueryRowContext(ctx, `SELECT `+noteColumns+` FROM room_notes WHERE room_id = ? AND id = ?`, roomID, id).Scan)
}

// UpdateNote changes a note's text.
func (s *Store) UpdateNote(ctx context.Context, roomID, id, body string) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE room_notes SET body = ?, updated_at = ? WHERE room_id = ? AND id = ?`, body, now(), roomID, id))
}

// DeleteNote removes a note.
func (s *Store) DeleteNote(ctx context.Context, roomID, id string) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM room_notes WHERE room_id = ? AND id = ?`, roomID, id))
}

// NotesMarkdown renders notes for the agents' read-only room memory.
func NotesMarkdown(notes []Note) string {
	if len(notes) == 0 {
		return "# Notes\n\nNo notes yet.\n"
	}
	var b strings.Builder
	b.WriteString("# Notes\n")
	for _, n := range notes {
		b.WriteString("\n- " + n.CreatedAt.Format("2006-01-02") + ", " + n.AuthorName + ": " + strings.ReplaceAll(strings.TrimSpace(n.Body), "\n", "\n  ") + "\n")
	}
	return b.String()
}
