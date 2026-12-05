package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/sunset-valley/abbot/server/internal/ids"
)

// To-do statuses.
const (
	TodoOpen      = "open"
	TodoDone      = "done"
	TodoDismissed = "dismissed"
)

// ValidTodoStatus reports whether s is a to-do status.
func ValidTodoStatus(s string) bool {
	return s == TodoOpen || s == TodoDone || s == TodoDismissed
}

// TodoKeep is how long a closed to-do stays in the list.
const TodoKeep = 30 * 24 * time.Hour

// Todo is something only the owner can do, which an agent noticed.
type Todo struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Detail    string     `json:"detail"`
	Status    string     `json:"status"`
	Note      string     `json:"note"`      // why it was closed, from the agent that closed it
	ClosedBy  string     `json:"closed_by"` // "owner" or the agent's name
	RoomID    string     `json:"room_id,omitempty"`
	AgentID   string     `json:"agent_id,omitempty"`
	MessageID string     `json:"message_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ClosedAt  *time.Time `json:"closed_at,omitempty"`
}

const todoColumns = `id, title, detail, status, note, closed_by, COALESCE(room_id, ''), COALESCE(agent_id, ''), COALESCE(message_id, ''), created_at, updated_at, closed_at`

func scanTodo(scan func(...any) error) (Todo, error) {
	var t Todo
	var created, updated string
	var closed sql.NullString
	if err := scan(&t.ID, &t.Title, &t.Detail, &t.Status, &t.Note, &t.ClosedBy, &t.RoomID, &t.AgentID, &t.MessageID, &created, &updated, &closed); err != nil {
		return Todo{}, notFound(err)
	}
	t.CreatedAt, t.UpdatedAt = parseTime(created), parseTime(updated)
	if closed.Valid {
		c := parseTime(closed.String)
		t.ClosedAt = &c
	}
	return t, nil
}

// CreateTodo stores a new open to-do and fills in its ID and times.
func (s *Store) CreateTodo(ctx context.Context, t Todo) (Todo, error) {
	t.ID = ids.New("todo")
	t.Status = TodoOpen
	t.CreatedAt = time.Now().UTC()
	t.UpdatedAt = t.CreatedAt
	_, err := s.DB.ExecContext(ctx, `INSERT INTO todos (id, title, detail, status, room_id, agent_id, message_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Title, t.Detail, t.Status, nullable(t.RoomID), nullable(t.AgentID), nullable(t.MessageID),
		formatTime(t.CreatedAt), formatTime(t.UpdatedAt))
	return t, err
}

// GetTodo returns one to-do.
func (s *Store) GetTodo(ctx context.Context, id string) (Todo, error) {
	return scanTodo(s.DB.QueryRowContext(ctx, `SELECT `+todoColumns+` FROM todos WHERE id = ?`, id).Scan)
}

// SetTodoStatus opens or closes a to-do. Closing records who closed it and
// why; reopening clears that.
func (s *Store) SetTodoStatus(ctx context.Context, id, status, closedBy, note string) (Todo, error) {
	t, err := s.GetTodo(ctx, id)
	if err != nil {
		return Todo{}, err
	}
	now := time.Now().UTC()
	t.Status, t.UpdatedAt = status, now
	if status == TodoOpen {
		t.ClosedBy, t.Note, t.ClosedAt = "", "", nil
	} else {
		t.ClosedBy, t.Note, t.ClosedAt = closedBy, note, &now
	}
	var closed any
	if t.ClosedAt != nil {
		closed = formatTime(*t.ClosedAt)
	}
	err = affected(s.DB.ExecContext(ctx, `UPDATE todos SET status = ?, note = ?, closed_by = ?, closed_at = ?, updated_at = ? WHERE id = ?`,
		t.Status, t.Note, t.ClosedBy, closed, formatTime(t.UpdatedAt), t.ID))
	return t, err
}

// OpenTodos lists open to-dos, oldest first.
func (s *Store) OpenTodos(ctx context.Context) ([]Todo, error) {
	return s.queryTodos(ctx, `SELECT `+todoColumns+` FROM todos WHERE status = 'open' ORDER BY created_at`)
}

// Todos lists open to-dos and those closed within TodoKeep, newest first.
func (s *Store) Todos(ctx context.Context) ([]Todo, error) {
	since := formatTime(time.Now().Add(-TodoKeep))
	return s.queryTodos(ctx, `SELECT `+todoColumns+` FROM todos WHERE status = 'open' OR closed_at >= ? ORDER BY created_at DESC`, since)
}

func (s *Store) queryTodos(ctx context.Context, q string, args ...any) ([]Todo, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Todo{}
	for rows.Next() {
		t, err := scanTodo(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
