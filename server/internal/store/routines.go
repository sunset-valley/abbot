package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/ids"
)

// Routine run statuses.
const (
	RunRunning = "running"
	RunOK      = "ok"
	RunQuiet   = "quiet"
	RunFailed  = "failed"
	RunSkipped = "skipped"
	RunMissed  = "missed"
	RunCapped  = "capped"
)

// Missed-run policies.
const (
	MissedSkip = "skip"
	MissedOnce = "once"
)

// MaxRoutineState bounds the state a routine carries between runs.
const MaxRoutineState = 2000

// Routine wakes one agent in one conversation on a schedule.
type Routine struct {
	ID      string     `json:"id"`
	RoomID  string     `json:"room_id"`
	AgentID string     `json:"agent_id"`
	Name    string     `json:"name"`
	Prompt  string     `json:"prompt"`
	Cron    string     `json:"cron"`         // five fields, or empty for a one-off
	At      *time.Time `json:"at,omitempty"` // a one-off's time
	TZ      string     `json:"tz"`
	State   string     `json:"state"`
	Browser bool       `json:"browser"`
	// Connections gives runs the tools of the agent's connections (Gmail).
	Connections bool       `json:"connections"`
	Remember    bool       `json:"remember"`
	Missed      string     `json:"missed"`
	Enabled     bool       `json:"enabled"`
	NextRunAt   *time.Time `json:"next_run_at"`
	Failures    int        `json:"failures"`
	MissedAt    *time.Time `json:"missed_at,omitempty"`
	// MissedNoted: the owner was told runs are being missed; reset by the
	// next run.
	MissedNoted bool      `json:"-"`
	CreatedBy   string    `json:"created_by"` // "owner" or an agent ID
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// RoutineRun is one scheduled (or "Run now") run of a routine.
type RoutineRun struct {
	ID           string    `json:"id"`
	RoutineID    string    `json:"routine_id"`
	ScheduledAt  time.Time `json:"scheduled_at"`
	StartedAt    time.Time `json:"started_at"`
	Status       string    `json:"status"`
	TurnID       string    `json:"turn_id,omitempty"`
	Error        string    `json:"error,omitempty"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
}

// RunTime formats times the scheduler compares as text: whole seconds, so
// they sort as strings.
func RunTime(t time.Time) string { return t.UTC().Truncate(time.Second).Format("2006-01-02T15:04:05Z") }

func optTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return RunTime(*t)
}

const routineColumns = `id, room_id, agent_id, name, prompt, cron, at, tz, state, browser, remember, missed, enabled,
	next_run_at, failures, missed_at, missed_noted, created_by, created_at, updated_at, connections`

func scanRoutine(scan func(...any) error) (Routine, error) {
	var r Routine
	var at, created, updated string
	var next, missed sql.NullString
	if err := scan(&r.ID, &r.RoomID, &r.AgentID, &r.Name, &r.Prompt, &r.Cron, &at, &r.TZ, &r.State, &r.Browser, &r.Remember,
		&r.Missed, &r.Enabled, &next, &r.Failures, &missed, &r.MissedNoted, &r.CreatedBy, &created, &updated, &r.Connections); err != nil {
		return Routine{}, notFound(err)
	}
	if at != "" {
		t := parseTime(at)
		r.At = &t
	}
	if next.Valid {
		t := parseTime(next.String)
		r.NextRunAt = &t
	}
	if missed.Valid {
		t := parseTime(missed.String)
		r.MissedAt = &t
	}
	r.CreatedAt, r.UpdatedAt = parseTime(created), parseTime(updated)
	return r, nil
}

func (s *Store) routinesWhere(ctx context.Context, where string, args ...any) ([]Routine, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+routineColumns+` FROM routines `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Routine{}
	for rows.Next() {
		r, err := scanRoutine(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CreateRoutine stores a new routine and fills in its ID and times.
func (s *Store) CreateRoutine(ctx context.Context, r Routine) (Routine, error) {
	r.ID = ids.New("rtn")
	r.CreatedAt = time.Now().UTC()
	r.UpdatedAt = r.CreatedAt
	at := ""
	if r.At != nil {
		at = RunTime(*r.At)
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO routines (id, room_id, agent_id, name, prompt, cron, at, tz, state, browser, remember, missed,
		enabled, next_run_at, failures, created_by, created_at, updated_at, connections) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
		r.ID, r.RoomID, r.AgentID, r.Name, r.Prompt, r.Cron, at, r.TZ, r.State, r.Browser, r.Remember, r.Missed,
		r.Enabled, optTime(r.NextRunAt), r.CreatedBy, formatTime(r.CreatedAt), formatTime(r.UpdatedAt), r.Connections)
	return r, err
}

// SaveRoutine writes a routine's settings, schedule and state.
func (s *Store) SaveRoutine(ctx context.Context, r Routine) error {
	at := ""
	if r.At != nil {
		at = RunTime(*r.At)
	}
	return affected(s.DB.ExecContext(ctx, `UPDATE routines SET name = ?, prompt = ?, cron = ?, at = ?, tz = ?, state = ?, browser = ?, connections = ?,
		remember = ?, missed = ?, enabled = ?, next_run_at = ?, failures = ?, missed_at = ?, missed_noted = ?, updated_at = ? WHERE id = ?`,
		r.Name, r.Prompt, r.Cron, at, r.TZ, r.State, r.Browser, r.Connections, r.Remember, r.Missed, r.Enabled, optTime(r.NextRunAt), r.Failures,
		optTime(r.MissedAt), r.MissedNoted, now(), r.ID))
}

// The scheduler moves next_run_at on its own, so the changes a run makes
// touch only their own columns.

// SetRoutineState saves the state a run keeps for the next one.
func (s *Store) SetRoutineState(ctx context.Context, id, state string) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE routines SET state = ?, updated_at = ? WHERE id = ?`, state, now(), id))
}

// RoutineRan clears the failure count and the missed-run notice after a
// run that worked.
func (s *Store) RoutineRan(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE routines SET failures = 0, missed_noted = 0, updated_at = ? WHERE id = ?`, now(), id)
	return err
}

// RoutineFailed counts a failed run and pauses the routine at limit
// failures in a row. It reports the count and whether this paused it.
func (s *Store) RoutineFailed(ctx context.Context, id string, limit int) (int, bool, error) {
	var n int
	var enabled bool
	err := s.DB.QueryRowContext(ctx, `UPDATE routines SET failures = failures + 1, updated_at = ? WHERE id = ? RETURNING failures, enabled`, now(), id).Scan(&n, &enabled)
	if err != nil {
		return 0, false, notFound(err)
	}
	if n < limit || !enabled {
		return n, false, nil
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE routines SET enabled = 0, next_run_at = NULL, missed_at = NULL WHERE id = ?`, id)
	return n, true, err
}

// RoutineMissed records a run missed while the computer was offline: with
// hold, the run is kept to make up once (a one-off stays on until then).
// It reports whether the owner still has to be told.
func (s *Store) RoutineMissed(ctx context.Context, id string, at time.Time, hold bool) (bool, error) {
	var noted bool
	if err := s.DB.QueryRowContext(ctx, `SELECT missed_noted FROM routines WHERE id = ?`, id).Scan(&noted); err != nil {
		return false, notFound(err)
	}
	if hold {
		if _, err := s.DB.ExecContext(ctx, `UPDATE routines SET missed_at = COALESCE(missed_at, ?), enabled = 1 WHERE id = ?`, RunTime(at), id); err != nil {
			return false, err
		}
	}
	if noted {
		return false, nil
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE routines SET missed_noted = 1, updated_at = ? WHERE id = ?`, now(), id)
	return true, err
}

// EndOneOff turns a one-off routine off once its held run is taken.
func (s *Store) EndOneOff(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE routines SET enabled = 0 WHERE id = ? AND cron = '' AND next_run_at IS NULL`, id)
	return err
}

// GetRoutine returns one routine.
func (s *Store) GetRoutine(ctx context.Context, id string) (Routine, error) {
	return scanRoutine(s.DB.QueryRowContext(ctx, `SELECT `+routineColumns+` FROM routines WHERE id = ?`, id).Scan)
}

// DeleteRoutine removes a routine and its runs.
func (s *Store) DeleteRoutine(ctx context.Context, id string) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM routines WHERE id = ?`, id))
}

// Routines lists routines, all of them or one conversation's (roomID), by
// name.
func (s *Store) Routines(ctx context.Context, roomID string) ([]Routine, error) {
	if roomID == "" {
		return s.routinesWhere(ctx, `ORDER BY name COLLATE NOCASE, created_at`)
	}
	return s.routinesWhere(ctx, `WHERE room_id = ? ORDER BY name COLLATE NOCASE, created_at`, roomID)
}

// AgentRoutines lists the routines that wake an agent in a conversation.
func (s *Store) AgentRoutines(ctx context.Context, agentID, roomID string) ([]Routine, error) {
	return s.routinesWhere(ctx, `WHERE agent_id = ? AND room_id = ? ORDER BY name COLLATE NOCASE, created_at`, agentID, roomID)
}

// FindRoutine finds an agent's routine in a conversation by ID or name
// (case-insensitive).
func (s *Store) FindRoutine(ctx context.Context, agentID, roomID, ref string) (Routine, error) {
	ref = strings.TrimSpace(ref)
	rs, err := s.routinesWhere(ctx, `WHERE agent_id = ? AND room_id = ? AND (id = ? OR name = ? COLLATE NOCASE) ORDER BY created_at LIMIT 1`,
		agentID, roomID, ref, ref)
	if err != nil {
		return Routine{}, err
	}
	if len(rs) == 0 {
		return Routine{}, ErrNotFound
	}
	return rs[0], nil
}

// DueRoutines lists enabled routines whose next run is at or before now,
// and those holding a missed run to make up.
func (s *Store) DueRoutines(ctx context.Context, now time.Time) ([]Routine, error) {
	return s.routinesWhere(ctx, `WHERE enabled = 1 AND ((next_run_at IS NOT NULL AND next_run_at <= ?) OR missed_at IS NOT NULL)
		ORDER BY next_run_at`, RunTime(now))
}

// ClaimRoutineRun moves a routine's next run from what the scheduler saw to
// next (nil for none, which also turns a finished one-off off). It reports
// false if something else changed it first, so a run never starts twice.
func (s *Store) ClaimRoutineRun(ctx context.Context, id string, seen time.Time, next *time.Time, oneOff bool) (bool, error) {
	q := `UPDATE routines SET next_run_at = ?, updated_at = ? WHERE id = ? AND enabled = 1 AND next_run_at = ?`
	if oneOff {
		q = `UPDATE routines SET next_run_at = ?, enabled = 0, updated_at = ? WHERE id = ? AND enabled = 1 AND next_run_at = ?`
	}
	res, err := s.DB.ExecContext(ctx, q, optTime(next), now(), id, RunTime(seen))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ClaimMissedRun takes a routine's held missed run, once.
func (s *Store) ClaimMissedRun(ctx context.Context, id string, missed time.Time) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE routines SET missed_at = NULL, updated_at = ? WHERE id = ? AND missed_at = ?`, now(), id, RunTime(missed))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// PauseRoutines turns off a conversation's routines, or only one agent's
// there (agentID), and returns those it turned off.
func (s *Store) PauseRoutines(ctx context.Context, roomID, agentID string) ([]Routine, error) {
	where, args := `WHERE room_id = ? AND enabled = 1`, []any{roomID}
	if agentID != "" {
		where += ` AND agent_id = ?`
		args = append(args, agentID)
	}
	rs, err := s.routinesWhere(ctx, where, args...)
	if err != nil {
		return nil, err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE routines SET enabled = 0, next_run_at = NULL, missed_at = NULL, updated_at = ? `+where,
		append([]any{now()}, args...)...)
	return rs, err
}

// AddRoutineRun records a run.
func (s *Store) AddRoutineRun(ctx context.Context, run RoutineRun) (RoutineRun, error) {
	run.ID = ids.New("run")
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now()
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO routine_runs (id, routine_id, scheduled_at, started_at, status, turn_id, error) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.RoutineID, RunTime(run.ScheduledAt), RunTime(run.StartedAt), run.Status, nullable(run.TurnID), run.Error)
	return run, err
}

// FinishRoutineRun sets a run's outcome.
func (s *Store) FinishRoutineRun(ctx context.Context, id, status, errText string) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE routine_runs SET status = ?, error = ? WHERE id = ?`, status, errText, id))
}

// FailStaleRuns marks runs left "running" by a server restart as failed.
func (s *Store) FailStaleRuns(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE routine_runs SET status = 'failed', error = 'The server restarted during the run.' WHERE status = 'running'`)
	return err
}

const runUsage = `COALESCE(json_extract(t.usage, '$.input_tokens'), 0), COALESCE(json_extract(t.usage, '$.output_tokens'), 0)`

// RoutineRuns returns a routine's latest runs, newest first, with their
// turns' token usage.
func (s *Store) RoutineRuns(ctx context.Context, routineID string, limit int) ([]RoutineRun, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id, r.routine_id, r.scheduled_at, r.started_at, r.status, COALESCE(r.turn_id, ''), r.error, `+runUsage+`
		FROM routine_runs r LEFT JOIN turns t ON t.id = r.turn_id WHERE r.routine_id = ? ORDER BY r.started_at DESC, r.rowid DESC LIMIT ?`, routineID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RoutineRun{}
	for rows.Next() {
		var r RoutineRun
		var sched, started string
		if err := rows.Scan(&r.ID, &r.RoutineID, &sched, &started, &r.Status, &r.TurnID, &r.Error, &r.InputTokens, &r.OutputTokens); err != nil {
			return nil, err
		}
		r.ScheduledAt, r.StartedAt = parseTime(sched), parseTime(started)
		out = append(out, r)
	}
	return out, rows.Err()
}

// RoutineUsage totals one routine's runs since a time.
type RoutineUsage struct {
	Runs         map[string]int `json:"runs"` // by status
	InputTokens  int64          `json:"input_tokens"`
	OutputTokens int64          `json:"output_tokens"`
}

// RoutinesUsage totals every routine's runs since a time, by routine ID.
func (s *Store) RoutinesUsage(ctx context.Context, since time.Time) (map[string]*RoutineUsage, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT r.routine_id, r.status, COUNT(*), COALESCE(SUM(json_extract(t.usage, '$.input_tokens')), 0),
		COALESCE(SUM(json_extract(t.usage, '$.output_tokens')), 0)
		FROM routine_runs r LEFT JOIN turns t ON t.id = r.turn_id WHERE r.started_at >= ? GROUP BY r.routine_id, r.status`, RunTime(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*RoutineUsage{}
	for rows.Next() {
		var id, status string
		var n int
		var in, outTok int64
		if err := rows.Scan(&id, &status, &n, &in, &outTok); err != nil {
			return nil, err
		}
		u := out[id]
		if u == nil {
			u = &RoutineUsage{Runs: map[string]int{}}
			out[id] = u
		}
		u.Runs[status] += n
		u.InputTokens += in
		u.OutputTokens += outTok
	}
	return out, rows.Err()
}

// RoutineTokensSince sums input and output tokens of all routine runs since
// a time, for the daily budget.
func (s *Store) RoutineTokensSince(ctx context.Context, since time.Time) (int64, error) {
	var n int64
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(COALESCE(json_extract(t.usage, '$.input_tokens'), 0) + COALESCE(json_extract(t.usage, '$.output_tokens'), 0)), 0)
		FROM routine_runs r JOIN turns t ON t.id = r.turn_id WHERE r.started_at >= ?`, RunTime(since)).Scan(&n)
	return n, err
}
