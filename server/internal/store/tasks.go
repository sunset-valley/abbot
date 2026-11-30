package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/ids"
)

// Task statuses.
const (
	TaskTodo      = "todo"
	TaskDoing     = "doing"
	TaskDone      = "done"
	TaskBlocked   = "blocked"
	TaskCancelled = "cancelled"
)

// ValidTaskStatus reports whether s is a task status.
func ValidTaskStatus(s string) bool {
	switch s {
	case TaskTodo, TaskDoing, TaskDone, TaskBlocked, TaskCancelled:
		return true
	}
	return false
}

// Task is one item on a room's board.
type Task struct {
	ID         string    `json:"id"`
	RoomID     string    `json:"room_id"`
	Num        int       `json:"num"`
	Title      string    `json:"title"`
	Detail     string    `json:"detail"`
	AssigneeID string    `json:"assignee_id,omitempty"`
	Status     string    `json:"status"`
	Deps       []int     `json:"deps"`
	Result     string    `json:"result"`
	Error      string    `json:"error"`
	CreatedBy  string    `json:"created_by"`
	TurnID     string    `json:"turn_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Open reports whether the task still needs work.
func (t Task) Open() bool { return t.Status != TaskDone && t.Status != TaskCancelled }

const taskColumns = `id, room_id, num, title, detail, COALESCE(assignee_id, ''), status, deps, result, error, created_by, COALESCE(turn_id, ''), created_at, updated_at`

func scanTask(scan func(...any) error) (Task, error) {
	var t Task
	var deps, created, updated string
	if err := scan(&t.ID, &t.RoomID, &t.Num, &t.Title, &t.Detail, &t.AssigneeID, &t.Status, &deps, &t.Result, &t.Error, &t.CreatedBy, &t.TurnID, &created, &updated); err != nil {
		return Task{}, notFound(err)
	}
	if json.Unmarshal([]byte(deps), &t.Deps) != nil || t.Deps == nil {
		t.Deps = []int{}
	}
	t.CreatedAt, t.UpdatedAt = parseTime(created), parseTime(updated)
	return t, nil
}

func depsJSON(deps []int) string {
	if deps == nil {
		deps = []int{}
	}
	sort.Ints(deps)
	b, _ := json.Marshal(deps)
	return string(b)
}

// CreateTask adds a task with the room's next number.
func (s *Store) CreateTask(ctx context.Context, t Task) (Task, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(num), 0) + 1 FROM tasks WHERE room_id = ?`, t.RoomID).Scan(&t.Num); err != nil {
		return Task{}, err
	}
	t.ID = ids.New("task")
	if t.Status == "" {
		t.Status = TaskTodo
	}
	t.CreatedAt = time.Now().UTC()
	t.UpdatedAt = t.CreatedAt
	if t.Deps == nil {
		t.Deps = []int{}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO tasks (id, room_id, num, title, detail, assignee_id, status, deps, result, error, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?)`,
		t.ID, t.RoomID, t.Num, t.Title, t.Detail, nullable(t.AssigneeID), t.Status, depsJSON(t.Deps), t.Result, t.CreatedBy,
		formatTime(t.CreatedAt), formatTime(t.UpdatedAt)); err != nil {
		return Task{}, err
	}
	return t, tx.Commit()
}

// SaveTask writes a task's editable fields.
func (s *Store) SaveTask(ctx context.Context, t Task) (Task, error) {
	t.UpdatedAt = time.Now().UTC()
	err := affected(s.DB.ExecContext(ctx, `UPDATE tasks SET title = ?, detail = ?, assignee_id = ?, status = ?, deps = ?, result = ?, error = ?, turn_id = ?, updated_at = ? WHERE id = ?`,
		t.Title, t.Detail, nullable(t.AssigneeID), t.Status, depsJSON(t.Deps), t.Result, t.Error, nullable(t.TurnID), formatTime(t.UpdatedAt), t.ID))
	return t, err
}

// RoomTasks lists a room's tasks by number.
func (s *Store) RoomTasks(ctx context.Context, roomID string) ([]Task, error) {
	return s.queryTasks(ctx, `SELECT `+taskColumns+` FROM tasks WHERE room_id = ? ORDER BY num`, roomID)
}

// TurnTasks lists the tasks a turn is working on.
func (s *Store) TurnTasks(ctx context.Context, turnID string) ([]Task, error) {
	return s.queryTasks(ctx, `SELECT `+taskColumns+` FROM tasks WHERE turn_id = ? ORDER BY num`, turnID)
}

// RoomsWithOpenTasks lists rooms that have todo tasks.
func (s *Store) RoomsWithOpenTasks(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT room_id FROM tasks WHERE status = 'todo'`)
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

func (s *Store) queryTasks(ctx context.Context, q string, args ...any) ([]Task, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		t, err := scanTask(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetTask returns a room's task by number.
func (s *Store) GetTask(ctx context.Context, roomID string, num int) (Task, error) {
	return scanTask(s.DB.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE room_id = ? AND num = ?`, roomID, num).Scan)
}

// GetTaskByID returns one task.
func (s *Store) GetTaskByID(ctx context.Context, id string) (Task, error) {
	return scanTask(s.DB.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE id = ?`, id).Scan)
}

// DepCycle reports whether giving task num these deps would make a cycle,
// given the room's tasks.
func DepCycle(tasks []Task, num int, deps []int) bool {
	graph := map[int][]int{}
	for _, t := range tasks {
		graph[t.Num] = t.Deps
	}
	graph[num] = deps
	seen := map[int]bool{}
	var walk func(n int) bool
	walk = func(n int) bool {
		if n == num {
			return true
		}
		if seen[n] {
			return false
		}
		seen[n] = true
		for _, d := range graph[n] {
			if walk(d) {
				return true
			}
		}
		return false
	}
	for _, d := range deps {
		if walk(d) {
			return true
		}
	}
	return false
}

// TasksMarkdown renders the board for the agents' read-only room memory.
func TasksMarkdown(tasks []Task, agentName func(string) string) string {
	if len(tasks) == 0 {
		return "# Tasks\n\nNo tasks yet.\n"
	}
	var b strings.Builder
	b.WriteString("# Tasks\n")
	for _, t := range tasks {
		b.WriteString("\n## #" + fmt.Sprint(t.Num) + " " + t.Title + "\n\n")
		who := "unassigned"
		if t.AssigneeID != "" {
			who = "@" + agentName(t.AssigneeID)
		}
		b.WriteString("- Status: " + t.Status + ", " + who + "\n")
		if len(t.Deps) > 0 {
			var ds []string
			for _, d := range t.Deps {
				ds = append(ds, "#"+fmt.Sprint(d))
			}
			b.WriteString("- Depends on: " + strings.Join(ds, ", ") + "\n")
		}
		if d := strings.TrimSpace(t.Detail); d != "" {
			b.WriteString("- Detail: " + strings.ReplaceAll(d, "\n", "\n  ") + "\n")
		}
		if r := strings.TrimSpace(t.Result); r != "" {
			b.WriteString("- Result: " + strings.ReplaceAll(r, "\n", "\n  ") + "\n")
		}
		if t.Error != "" && t.Status == TaskBlocked {
			b.WriteString("- Blocked: " + t.Error + "\n")
		}
	}
	return b.String()
}

// ---- Self-started turn budget ----

// TakeAutoTurn counts one turn the room starts on its own. It returns false
// once the room has started limit of them since the owner's last message;
// justPaused is true the first time that happens, so the pause is announced
// once.
func (s *Store) TakeAutoTurn(ctx context.Context, roomID string, limit int) (ok, justPaused bool, err error) {
	var n int
	var paused bool
	err = s.DB.QueryRowContext(ctx, `SELECT auto_turns, paused FROM rooms WHERE id = ?`, roomID).Scan(&n, &paused)
	if err == sql.ErrNoRows {
		return false, false, ErrNotFound
	}
	if err != nil {
		return false, false, err
	}
	if n >= limit {
		if paused {
			return false, false, nil
		}
		_, err = s.DB.ExecContext(ctx, `UPDATE rooms SET paused = 1 WHERE id = ?`, roomID)
		return false, true, err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE rooms SET auto_turns = auto_turns + 1 WHERE id = ?`, roomID)
	return true, false, err
}

// RoomPaused reports whether the room is paused at its self-started cap.
func (s *Store) RoomPaused(ctx context.Context, roomID string) (bool, error) {
	var paused bool
	err := s.DB.QueryRowContext(ctx, `SELECT paused FROM rooms WHERE id = ?`, roomID).Scan(&paused)
	return paused, notFound(err)
}

// AgentInRoom reports whether the agent is a member of the room.
func (s *Store) AgentInRoom(ctx context.Context, roomID, agentID string) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM room_agents WHERE room_id = ? AND agent_id = ?`, roomID, agentID).Scan(&n)
	return n > 0, err
}

// ResetAutoTurns starts the room's count over, on an owner message. It
// reports whether the room was paused.
func (s *Store) ResetAutoTurns(ctx context.Context, roomID string) (bool, error) {
	var paused bool
	if err := s.DB.QueryRowContext(ctx, `SELECT paused FROM rooms WHERE id = ?`, roomID).Scan(&paused); err != nil {
		return false, notFound(err)
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE rooms SET auto_turns = 0, paused = 0 WHERE id = ?`, roomID)
	return paused, err
}
