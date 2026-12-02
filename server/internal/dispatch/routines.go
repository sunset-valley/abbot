package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/protocol"
	"github.com/sunset-valley/abbot/server/internal/schedule"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// EventRoutinesChanged tells clients routines or their runs changed.
const EventRoutinesChanged = "routines.changed"

// NothingNew is the whole reply of a run that found nothing to report.
const NothingNew = "NOTHING_NEW"

const (
	routineEvery = 30 * time.Second
	// routineGrace is how late a run may start before it counts as missed
	// (the server was down at the time).
	routineGrace = 10 * time.Minute
	// missedWindow is how old a missed run may be and still run once.
	missedWindow = 12 * time.Hour
	// routineFailLimit failed runs in a row pause a routine.
	routineFailLimit = 3
	// DefaultRoutineBudget is the daily token budget across all routines.
	DefaultRoutineBudget = 1_000_000
	maxRoutineName       = 80
	maxRoutinePrompt     = 4000
)

// RoutineError is a routine change refused for a reason the caller can fix.
type RoutineError struct{ Err error }

func (e *RoutineError) Error() string { return e.Err.Error() }

// IsRoutineError reports a refused routine change.
func IsRoutineError(err error) bool {
	var re *RoutineError
	return errors.As(err, &re)
}

// ErrAgentBusy means the agent is replying in that conversation right now.
var ErrAgentBusy = errors.New("the agent is busy in this conversation; try again when it has replied")

// ErrBudgetUsed means today's routine token budget is used up.
var ErrBudgetUsed = errors.New("today's routine token budget is used up; raise it in Settings → Routines or wait until tomorrow")

// ---- Settings ----

// RoutineSettings are the owner's time zone (the default for new routines,
// and what "today" means for the budget) and the daily token budget across
// all routines (0: no budget). With FollowBrowser the time zone is the one the
// owner's browser last reported, so it moves with them; otherwise it is fixed.
type RoutineSettings struct {
	TimeZone      string `json:"timezone"`
	FollowBrowser bool   `json:"follow_browser"`
	Budget        int64  `json:"budget"`
}

const (
	metaRoutineTimeZone = "routine_timezone" // a fixed zone; empty to follow the browser
	metaBrowserTimeZone = "browser_timezone" // the zone the owner's browser last reported
)

// LoadRoutineSettings reads the routine settings, with defaults: follow the
// browser, and UTC until a browser has reported its zone.
func LoadRoutineSettings(ctx context.Context, st *store.Store) RoutineSettings {
	s := RoutineSettings{TimeZone: "UTC", FollowBrowser: true, Budget: DefaultRoutineBudget}
	if v, _ := st.GetMeta(ctx, metaRoutineTimeZone); validZone(v) {
		s.TimeZone, s.FollowBrowser = v, false
	} else if v, _ := st.GetMeta(ctx, metaBrowserTimeZone); validZone(v) {
		s.TimeZone = v
	}
	if v, _ := st.GetMeta(ctx, "routine_budget"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
			s.Budget = n
		}
	}
	return s
}

func validZone(tz string) bool {
	if tz == "" || tz == "Local" {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

// Validate checks the settings. With FollowBrowser the time zone is the
// browser's current one.
func (s RoutineSettings) Validate() error {
	if !validZone(s.TimeZone) {
		return fmt.Errorf("unknown time zone %q", s.TimeZone)
	}
	if s.Budget < 0 {
		return errors.New("the budget cannot be negative")
	}
	return nil
}

// SaveRoutineSettings stores the settings.
func SaveRoutineSettings(ctx context.Context, st *store.Store, s RoutineSettings) error {
	fixed := s.TimeZone
	if s.FollowBrowser {
		fixed = ""
		if err := SaveBrowserTimeZone(ctx, st, s.TimeZone); err != nil {
			return err
		}
	}
	if err := st.SetMeta(ctx, metaRoutineTimeZone, fixed); err != nil {
		return err
	}
	return st.SetMeta(ctx, "routine_budget", strconv.FormatInt(s.Budget, 10))
}

// SaveBrowserTimeZone records the zone the owner's browser is in, which the
// settings use while they follow the browser.
func SaveBrowserTimeZone(ctx context.Context, st *store.Store, tz string) error {
	if !validZone(tz) {
		return fmt.Errorf("unknown time zone %q", tz)
	}
	return st.SetMeta(ctx, metaBrowserTimeZone, tz)
}

// dayStart is the start of today in the owner's time zone.
func dayStart(now time.Time, tz string) time.Time {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	t := now.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

// RoutineTokensToday is today's routine usage, for the budget.
func (d *Dispatcher) RoutineTokensToday(ctx context.Context, now time.Time) (int64, RoutineSettings, error) {
	s := LoadRoutineSettings(ctx, d.store)
	n, err := d.store.RoutineTokensSince(ctx, dayStart(now, s.TimeZone))
	return n, s, err
}

// ---- Schedules ----

// RoutineInput is a routine's settings as the owner or an agent sends them.
// Nil fields keep their value on update.
type RoutineInput struct {
	Name    *string `json:"name"`
	Prompt  *string `json:"prompt"`
	Cron    *string `json:"cron"`
	At      *string `json:"at"` // "2026-12-01 09:00" in TZ, RFC 3339, or "in 5m"
	TZ      *string `json:"tz"`
	State   *string `json:"state"`
	Browser *bool   `json:"browser"`
	// Connections gives runs the agent's connection tools (Gmail, Calendar).
	Connections *bool   `json:"connections"`
	Remember    *bool   `json:"remember"`
	Missed      *string `json:"missed"`
	Enabled     *bool   `json:"enabled"`
}

// onlyState reports whether the input changes nothing but the state.
func (in RoutineInput) onlyState() bool {
	return in.Name == nil && in.Prompt == nil && in.Cron == nil && in.At == nil && in.TZ == nil &&
		in.Browser == nil && in.Connections == nil && in.Remember == nil && in.Missed == nil && in.Enabled == nil
}

// parseAt reads a one-off time in loc, or a delay from now such as "in 5m".
func parseAt(s string, loc *time.Location, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(strings.ToLower(s), "in "); ok {
		d, err := time.ParseDuration(strings.ReplaceAll(rest, " ", ""))
		if err != nil || d <= 0 {
			return time.Time{}, fmt.Errorf("could not read the delay %q; use a Go duration such as \"in 5m\" or \"in 2h30m\"", s)
		}
		return now.Add(d).Truncate(time.Second), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("could not read the time %q; use YYYY-MM-DD HH:MM or a delay such as \"in 5m\"", s)
}

// apply changes r by in and checks the result, computing its next run.
func (d *Dispatcher) applyRoutine(ctx context.Context, r *store.Routine, in RoutineInput, now time.Time) error {
	if in.Name != nil {
		r.Name = strings.TrimSpace(*in.Name)
	}
	if in.Prompt != nil {
		r.Prompt = strings.TrimSpace(*in.Prompt)
	}
	if in.State != nil {
		r.State = strings.TrimSpace(*in.State)
	}
	if in.Browser != nil {
		r.Browser = *in.Browser
	}
	if in.Connections != nil {
		r.Connections = *in.Connections
	}
	if in.Remember != nil {
		r.Remember = *in.Remember
	}
	if in.Missed != nil {
		r.Missed = *in.Missed
	}
	if in.TZ != nil {
		r.TZ = strings.TrimSpace(*in.TZ)
	}
	if r.TZ == "" {
		r.TZ = LoadRoutineSettings(ctx, d.store).TimeZone
	}
	if r.Missed == "" {
		r.Missed = store.MissedSkip
	}
	schedChanged := in.Cron != nil || in.At != nil || in.TZ != nil
	if in.Cron != nil {
		r.Cron = strings.Join(strings.Fields(*in.Cron), " ")
		if r.Cron != "" {
			r.At = nil
		}
	}
	loc, err := time.LoadLocation(r.TZ)
	if err != nil || r.TZ == "Local" {
		return fmt.Errorf("unknown time zone %q; use an IANA name such as Asia/Shanghai", r.TZ)
	}
	if in.At != nil {
		if strings.TrimSpace(*in.At) == "" {
			r.At = nil
		} else {
			at, err := parseAt(*in.At, loc, now)
			if err != nil {
				return err
			}
			r.At = &at
			r.Cron = ""
		}
	}
	switch {
	case r.Name == "" || utf8.RuneCountInString(r.Name) > maxRoutineName:
		return fmt.Errorf("a routine needs a name of at most %d characters", maxRoutineName)
	case r.Prompt == "" || utf8.RuneCountInString(r.Prompt) > maxRoutinePrompt:
		return fmt.Errorf("a routine needs a prompt of at most %d characters", maxRoutinePrompt)
	case utf8.RuneCountInString(r.State) > store.MaxRoutineState:
		return fmt.Errorf("the state is %d characters; keep it to at most %d", utf8.RuneCountInString(r.State), store.MaxRoutineState)
	case r.Missed != store.MissedSkip && r.Missed != store.MissedOnce:
		return errors.New(`missed must be "skip" or "once"`)
	case r.Cron == "" && r.At == nil:
		return errors.New("a routine needs a schedule: a cron expression or a one-off time")
	}
	if r.Cron != "" {
		if _, err := schedule.Parse(r.Cron); err != nil {
			return err
		}
	}
	wasEnabled := r.Enabled
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	if !r.Enabled {
		r.NextRunAt, r.MissedAt = nil, nil
		return nil
	}
	if schedChanged || !wasEnabled || r.NextRunAt == nil {
		if !wasEnabled {
			r.Failures = 0
		}
		next := nextRun(*r, now)
		if next == nil {
			if r.At != nil {
				return errors.New("that time has already passed")
			}
			return errors.New("this schedule never runs")
		}
		r.NextRunAt = next
	}
	return nil
}

// nextRun is the routine's first run after now, or nil.
func nextRun(r store.Routine, now time.Time) *time.Time {
	if r.Cron == "" {
		if r.At != nil && r.At.After(now) {
			t := *r.At
			return &t
		}
		return nil
	}
	c, err := schedule.Parse(r.Cron)
	if err != nil {
		return nil
	}
	loc, err := time.LoadLocation(r.TZ)
	if err != nil {
		return nil
	}
	if t := c.Next(now, loc); !t.IsZero() {
		return &t
	}
	return nil
}

// PreviewRoutine checks a schedule and lists its next n runs.
func (d *Dispatcher) PreviewRoutine(ctx context.Context, in RoutineInput, now time.Time, n int) ([]time.Time, error) {
	r := store.Routine{Name: "preview", Prompt: "preview"}
	in.Enabled = ptr(true)
	if err := d.applyRoutine(ctx, &r, in, now); err != nil {
		return nil, &RoutineError{err}
	}
	return NextRuns(r, now, n), nil
}

// NextRuns lists up to n run times after now.
func NextRuns(r store.Routine, now time.Time, n int) []time.Time {
	var out []time.Time
	for len(out) < n {
		next := nextRun(r, now)
		if next == nil {
			break
		}
		out = append(out, *next)
		now = *next
		if r.Cron == "" {
			break
		}
	}
	return out
}

// DescribeSchedule says when a routine runs, for messages.
func DescribeSchedule(r store.Routine) string {
	if r.Cron == "" && r.At != nil {
		loc, err := time.LoadLocation(r.TZ)
		if err != nil {
			loc = time.UTC
		}
		return "once at " + r.At.In(loc).Format("2006-01-02 15:04") + " " + r.TZ
	}
	return "`" + r.Cron + "` " + r.TZ
}

func formatRuns(runs []time.Time, tz string) string {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	parts := make([]string, len(runs))
	for i, t := range runs {
		parts[i] = t.In(loc).Format("Mon 2006-01-02 15:04")
	}
	return strings.Join(parts, "; ") + " (" + tz + ")"
}

// ---- Owner and agent changes ----

// CreateRoutine checks and stores a new routine. createdBy is "owner" or
// the creating agent's ID.
func (d *Dispatcher) CreateRoutine(ctx context.Context, roomID, agentID, createdBy string, in RoutineInput, now time.Time) (store.Routine, error) {
	room, err := d.store.GetRoom(ctx, roomID)
	if err != nil {
		return store.Routine{}, err
	}
	if room.Archived {
		return store.Routine{}, &RoutineError{errors.New("the conversation is archived")}
	}
	ok, err := d.store.AgentInRoom(ctx, roomID, agentID)
	if err != nil {
		return store.Routine{}, err
	}
	if !ok {
		return store.Routine{}, &RoutineError{errors.New("the agent is not in this conversation")}
	}
	r := store.Routine{RoomID: roomID, AgentID: agentID, CreatedBy: createdBy}
	if in.Enabled == nil {
		in.Enabled = ptr(true) // agent- and owner-created routines are on at once
	}
	if err := d.applyRoutine(ctx, &r, in, now); err != nil {
		return store.Routine{}, &RoutineError{err}
	}
	r, err = d.store.CreateRoutine(ctx, r)
	if err != nil {
		return store.Routine{}, err
	}
	d.publishRoutines(roomID)
	return r, nil
}

func ptr[T any](v T) *T { return &v }

// UpdateRoutine changes a routine.
func (d *Dispatcher) UpdateRoutine(ctx context.Context, id string, in RoutineInput, now time.Time) (store.Routine, error) {
	r, err := d.store.GetRoutine(ctx, id)
	if err != nil {
		return store.Routine{}, err
	}
	if in.onlyState() && in.State != nil {
		state := strings.TrimSpace(*in.State)
		if n := utf8.RuneCountInString(state); n > store.MaxRoutineState {
			return store.Routine{}, &RoutineError{fmt.Errorf("the state is %d characters; keep it to at most %d", n, store.MaxRoutineState)}
		}
		if err := d.store.SetRoutineState(ctx, id, state); err != nil {
			return store.Routine{}, err
		}
		r.State = state
		d.publishRoutines(r.RoomID)
		return r, nil
	}
	if in.Enabled != nil && *in.Enabled && !r.Enabled {
		room, err := d.store.GetRoom(ctx, r.RoomID)
		if err != nil {
			return store.Routine{}, err
		}
		member, err := d.store.AgentInRoom(ctx, r.RoomID, r.AgentID)
		if err != nil {
			return store.Routine{}, err
		}
		if room.Archived || !member {
			return store.Routine{}, &RoutineError{errors.New("the agent is no longer in this conversation")}
		}
	}
	if err := d.applyRoutine(ctx, &r, in, now); err != nil {
		return store.Routine{}, &RoutineError{err}
	}
	if err := d.store.SaveRoutine(ctx, r); err != nil {
		return store.Routine{}, err
	}
	d.publishRoutines(r.RoomID)
	return r, nil
}

// DeleteRoutine removes a routine and its runs.
func (d *Dispatcher) DeleteRoutine(ctx context.Context, id string) error {
	r, err := d.store.GetRoutine(ctx, id)
	if err != nil {
		return err
	}
	if err := d.store.DeleteRoutine(ctx, id); err != nil {
		return err
	}
	d.publishRoutines(r.RoomID)
	return nil
}

// PauseRoutines turns off a conversation's routines, or one agent's there,
// when the room is archived or the agent leaves it.
func (d *Dispatcher) PauseRoutines(ctx context.Context, roomID, agentID string) {
	rs, err := d.store.PauseRoutines(ctx, roomID, agentID)
	if err != nil {
		d.logger.Error("dispatch.routines_pause_failed", "room_id", roomID, "error", err)
		return
	}
	if len(rs) > 0 {
		d.publishRoutines(roomID)
	}
}

func (d *Dispatcher) publishRoutines(roomID string) {
	d.hub.Publish(hub.Event{Type: EventRoutinesChanged, Data: map[string]string{"room_id": roomID}})
}

// ---- Scheduler ----

// RunRoutines starts due routines every 30 seconds until ctx ends.
func (d *Dispatcher) RunRoutines(ctx context.Context) {
	if err := d.store.FailStaleRuns(ctx); err != nil {
		d.logger.Error("dispatch.routine_stale_runs", "error", err)
	}
	// The first tick waits one interval, so computers reconnecting after a
	// server restart are back before their runs are judged offline.
	t := time.NewTicker(routineEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		d.RoutineTick(ctx, time.Now())
	}
}

// RoutineTick starts the routines due at now.
func (d *Dispatcher) RoutineTick(ctx context.Context, now time.Time) {
	due, err := d.store.DueRoutines(ctx, now)
	if err != nil {
		d.logger.Error("dispatch.routines_due_failed", "error", err)
		return
	}
	for _, r := range due {
		if r.NextRunAt != nil && !r.NextRunAt.After(now) {
			d.dueRoutine(ctx, r, now)
		} else if r.MissedAt != nil {
			d.makeUpRoutine(ctx, r, now)
		}
	}
}

// slotBusy reports whether the agent is replying in the routine's
// conversation, and whether that is this routine's own run.
func (d *Dispatcher) slotBusy(r store.Routine) (busy, own bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.running[key(r.AgentID, r.RoomID)]
	if t == nil {
		return false, false
	}
	return true, t.routine == r.ID
}

func (d *Dispatcher) dueRoutine(ctx context.Context, r store.Routine, now time.Time) {
	scheduled := *r.NextRunAt
	busy, own := d.slotBusy(r)
	late := now.Sub(scheduled)
	if busy && !own && late < missedWindow {
		// Wait for the agent's reply to end; the next tick tries again.
		d.mu.Lock()
		d.routineWaited[r.ID] = true
		d.mu.Unlock()
		return
	}
	d.mu.Lock()
	waited := d.routineWaited[r.ID]
	delete(d.routineWaited, r.ID)
	d.mu.Unlock()
	next := nextRun(r, now)
	ok, err := d.store.ClaimRoutineRun(ctx, r.ID, scheduled, next, r.Cron == "")
	if err != nil || !ok {
		return
	}
	switch {
	case own:
		d.recordRun(ctx, r, scheduled, store.RunSkipped, "The previous run had not finished.")
	case busy:
		d.recordRun(ctx, r, scheduled, store.RunMissed, "The agent was busy in this conversation.")
	case late > routineGrace && !waited:
		// The server was down at the scheduled time.
		if r.Missed == store.MissedOnce && late < missedWindow {
			d.runRoutine(ctx, r, scheduled, false)
		} else {
			d.recordRun(ctx, r, scheduled, store.RunMissed, "The server was not running at the scheduled time.")
		}
	default:
		d.runRoutine(ctx, r, scheduled, false)
	}
	d.publishRoutines(r.RoomID)
}

// makeUpRoutine runs a held missed run once the agent's computer is back,
// if it is less than 12 hours old.
func (d *Dispatcher) makeUpRoutine(ctx context.Context, r store.Routine, now time.Time) {
	missed := *r.MissedAt
	if now.Sub(missed) >= missedWindow {
		if ok, _ := d.store.ClaimMissedRun(ctx, r.ID, missed); ok {
			d.finishOneOff(ctx, r.ID)
		}
		return
	}
	agent, err := d.store.GetAgent(ctx, r.AgentID)
	if err != nil || !d.Online(agent.ComputerID) {
		return
	}
	if busy, _ := d.slotBusy(r); busy {
		return
	}
	if ok, err := d.store.ClaimMissedRun(ctx, r.ID, missed); err != nil || !ok {
		return
	}
	d.finishOneOff(ctx, r.ID)
	d.runRoutine(ctx, r, missed, false)
	d.publishRoutines(r.RoomID)
}

// finishOneOff turns a one-off routine off once its run is taken.
func (d *Dispatcher) finishOneOff(ctx context.Context, id string) {
	d.store.EndOneOff(ctx, id)
}

func (d *Dispatcher) recordRun(ctx context.Context, r store.Routine, scheduled time.Time, status, reason string) {
	if _, err := d.store.AddRoutineRun(ctx, store.RoutineRun{RoutineID: r.ID, ScheduledAt: scheduled, Status: status, Error: reason}); err != nil {
		d.logger.Error("dispatch.routine_run_failed", "routine_id", r.ID, "error", err)
	}
}

// RunRoutineNow starts a routine at once, for "Run now". It counts toward
// the daily budget like any run.
func (d *Dispatcher) RunRoutineNow(ctx context.Context, id string) error {
	r, err := d.store.GetRoutine(ctx, id)
	if err != nil {
		return err
	}
	if busy, _ := d.slotBusy(r); busy {
		return ErrAgentBusy
	}
	err = d.runRoutine(ctx, r, time.Now(), true)
	d.publishRoutines(r.RoomID)
	return err
}

// runRoutine starts one run, or records why it did not start. Manual runs
// report their errors instead of recording them.
func (d *Dispatcher) runRoutine(ctx context.Context, r store.Routine, scheduled time.Time, manual bool) error {
	used, settings, err := d.RoutineTokensToday(ctx, time.Now())
	if err != nil {
		return err
	}
	if settings.Budget > 0 && used >= settings.Budget {
		d.recordRun(ctx, r, scheduled, store.RunCapped, "Today's routine token budget is used up.")
		day := dayStart(time.Now(), settings.TimeZone).Format("2006-01-02")
		if v, _ := d.store.GetMeta(ctx, "routine_capped_day"); v != day {
			d.store.SetMeta(ctx, "routine_capped_day", day)
			d.postSystem(ctx, r.RoomID, fmt.Sprintf("Routines reached today's token budget (%d tokens): %s and other routines will not run until tomorrow. Change the budget in Settings → Routines.", settings.Budget, r.Name))
		}
		if manual {
			return ErrBudgetUsed
		}
		return nil
	}
	agent, err := d.store.GetAgent(ctx, r.AgentID)
	if err != nil {
		return err
	}
	room, err := d.store.GetRoom(ctx, r.RoomID)
	if err != nil {
		return err
	}
	d.mu.Lock()
	conn := d.conns[agent.ComputerID]
	d.mu.Unlock()
	if conn == nil {
		if manual {
			return ErrOffline
		}
		d.recordRun(ctx, r, scheduled, store.RunMissed, agent.Name+"'s computer was offline.")
		tell, err := d.store.RoutineMissed(ctx, r.ID, scheduled, r.Missed == store.MissedOnce)
		if err == nil && tell {
			msg := fmt.Sprintf("%s's computer is offline, so the routine %s did not run. You will not be told again until it runs.", agent.Name, r.Name)
			if r.Missed == store.MissedOnce {
				msg = fmt.Sprintf("%s's computer is offline, so the routine %s is waiting: it runs once when the computer is back, if that is within %d hours. You will not be told again until it runs.", agent.Name, r.Name, int(missedWindow.Hours()))
			}
			d.postSystem(ctx, r.RoomID, msg)
		}
		return nil
	}
	k := key(agent.ID, room.ID)
	d.mu.Lock()
	if d.running[k] != nil {
		d.mu.Unlock()
		if manual {
			return ErrAgentBusy
		}
		d.recordRun(ctx, r, scheduled, store.RunMissed, "The agent was busy in this conversation.")
		return nil
	}
	t := &turn{id: ids.New("turn"), key: k, agentID: agent.ID, roomID: room.ID, computerID: agent.ComputerID, routine: r.ID, hop: 1}
	d.running[k] = t
	d.byID[t.id] = t
	d.mu.Unlock()
	d.startRoutine(ctx, t, r, agent, room, conn, scheduled)
	return nil
}

func (d *Dispatcher) startRoutine(ctx context.Context, t *turn, r store.Routine, agent store.Agent, room store.Room, conn Conn, scheduled time.Time) {
	trigger, err := d.store.InsertRoutineMessage(ctx, store.Message{
		RoomID: room.ID, AuthorKind: "system", AuthorName: r.Name, Body: r.Prompt,
		Status: store.StatusComplete, TurnID: t.id, RoutineID: r.ID,
	}, r.Remember)
	if err != nil {
		d.release(t)
		return
	}
	t.triggerID = trigger.ID
	d.hub.Publish(hub.Event{Type: EventMessageCreated, Data: trigger})
	msg, err := d.store.InsertRoutineMessage(ctx, store.Message{
		RoomID: room.ID, AuthorKind: "agent", AgentID: agent.ID, AuthorName: agent.Name,
		Status: store.StatusStreaming, TurnID: t.id, RoutineID: r.ID,
	}, r.Remember)
	if err != nil {
		d.release(t)
		return
	}
	t.messageID = msg.ID
	d.hub.Publish(hub.Event{Type: EventMessageCreated, Data: msg})
	if err := d.store.CreateTurn(ctx, t.id, room.ID, agent.ID, msg.ID, agent.Model); err != nil {
		d.fail(t, store.StatusFailed, "Could not record the turn.")
		return
	}
	run, err := d.store.AddRoutineRun(ctx, store.RoutineRun{RoutineID: r.ID, ScheduledAt: scheduled, Status: store.RunRunning, TurnID: t.id})
	if err != nil {
		d.fail(t, store.StatusFailed, "Could not record the run.")
		return
	}
	t.runID = run.ID
	err = conn.Send(protocol.TypeTurnStart, protocol.TurnStart{
		TurnID:  t.id,
		RoomID:  room.ID,
		Agent:   protocol.TurnAgent{ID: agent.ID, Name: agent.Name, Provider: agent.Provider, Model: agent.Model, Effort: EffortFor(ctx, d.store, agent)},
		Prompt:  RoutinePrompt(agent, room, r, scheduled),
		DM:      room.IsDM(),
		Tools:   true,
		Routine: &protocol.TurnRoutine{ID: r.ID, Browser: r.Browser},
	})
	if err != nil {
		d.fail(t, store.StatusFailed, "Could not reach this agent's computer.")
	}
}

// RoutinePrompt is everything a run sends: no history, no brief, no tasks.
func RoutinePrompt(agent store.Agent, room store.Room, r store.Routine, scheduled time.Time) string {
	loc, err := time.LoadLocation(r.TZ)
	if err != nil {
		loc = time.UTC
	}
	where := "your direct conversation with the owner"
	if !room.IsDM() {
		where = "the chat room \"" + room.Name + "\""
	}
	var b strings.Builder
	b.WriteString("You are " + agent.Name + ", an AI agent. This is a scheduled run of your routine \"" + r.Name + "\" in " + where +
		", for " + scheduled.In(loc).Format("Monday 2006-01-02 15:04") + " " + r.TZ + ". Do the job below on your own; nobody is waiting to answer questions.\n")
	b.WriteString("Reply with a short report for the owner, in the language of the job: what you found or did, in plain sentences. " +
		"Only your text after your last tool call is posted, so do not narrate the steps as you go. " +
		"If you found nothing new and changed nothing, reply with exactly " + NothingNew + " and nothing else. " +
		"If you did something (sent, published, filed or removed items), say so in a sentence instead of " + NothingNew + ".\n")
	b.WriteString("Your working directory holds the conversation's shared files; refer to files by their relative path.\n")
	if BotTools(agent.Provider) {
		b.WriteString("Before you reply, save what the next run needs to tell what is new (what you reported, item IDs, a date; at most 2000 characters) " +
			"in the state field of the routine_update tool.\n")
	}
	if p := strings.TrimSpace(agent.SystemPrompt); p != "" {
		b.WriteString("\nYour instructions:\n" + p + "\n")
	}
	b.WriteString("\nThe job:\n" + r.Prompt + "\n")
	if s := strings.TrimSpace(r.State); s != "" {
		b.WriteString("\nState from the last run:\n" + s + "\n")
	} else {
		b.WriteString("\nThere is no state yet: this is the first run.\n")
	}
	return b.String()
}

// isNothingNew reports a reply that ends with a NOTHING_NEW line, allowing
// for markdown or a full stop around it. Models often write a line of
// commentary before it ("checked the inbox, no new mail"), and that still
// means there is nothing to report.
func isNothingNew(text string) bool {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Trim(lines[len(lines)-1], " \t\r`*_.\"'") == NothingNew
}

// quietRun reports a run with nothing to show: it said NOTHING_NEW, or it
// posted no text, files or cards at all. Quiet runs stay in the routine's
// run history but are hidden in the room.
func quietRun(text string, files, cards int) bool {
	if isNothingNew(text) {
		return true
	}
	return text == "" && files == 0 && cards == 0
}

// routineReply is what a run posts: the text after its last tool call when
// botd sent it, since the text before is commentary on the work in progress
// ("opening the bookmarks page now"), not a report.
func routineReply(m protocol.TurnDone) string {
	if f := strings.TrimSpace(m.Final); f != "" {
		return f
	}
	return strings.TrimSpace(m.Text)
}

func (d *Dispatcher) routineComplete(t *turn, m protocol.TurnDone) {
	ctx := context.Background()
	text := routineReply(m)
	cards := 0
	if cur, err := d.store.GetMessage(ctx, t.messageID); err == nil {
		cards = len(cur.Cards)
	}
	quiet := quietRun(text, len(m.Files), cards)
	if quiet {
		for _, id := range []string{t.triggerID, t.messageID} {
			d.store.SetMessageQuiet(ctx, id)
		}
		if trig, err := d.store.GetMessage(ctx, t.triggerID); err == nil {
			d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: trig})
		}
	}
	var body *string
	if text != "" {
		body = &text
	}
	msg, err := d.store.FinishMessage(ctx, t.messageID, store.StatusComplete, "", body)
	d.store.FinishTurn(ctx, t.id, "complete", m.Usage)
	if len(m.Files) > 0 {
		if err := d.store.SetMessageFiles(ctx, t.messageID, m.Files); err == nil {
			msg.Files = m.Files
		}
		d.hub.Publish(hub.Event{Type: EventFilesChanged, Data: map[string]string{"room_id": t.roomID}})
	}
	if err == nil {
		d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: msg})
	}
	status := store.RunOK
	if quiet {
		status = store.RunQuiet
	}
	d.store.FinishRoutineRun(ctx, t.runID, status, "")
	d.store.RoutineRan(ctx, t.routine)
	d.release(t)
	d.publishRoutines(t.roomID)
}

func (d *Dispatcher) routineFail(t *turn, status, reason string) {
	ctx := context.Background()
	if reason == "" {
		reason = "The run was stopped."
	}
	if t.messageID != "" {
		if msg, err := d.store.FinishMessage(ctx, t.messageID, status, reason, nil); err == nil {
			d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: msg})
		}
		d.store.FinishTurn(ctx, t.id, status, nil)
	}
	if t.runID != "" {
		d.store.FinishRoutineRun(ctx, t.runID, store.RunFailed, reason)
	}
	d.release(t)
	if status != store.StatusCancelled {
		n, paused, err := d.store.RoutineFailed(ctx, t.routine, routineFailLimit)
		if err == nil && paused {
			if r, err := d.store.GetRoutine(ctx, t.routine); err == nil {
				d.postSystem(ctx, r.RoomID, fmt.Sprintf("Paused the routine %s after %d failed runs in a row. Last error: %s", r.Name, n, reason))
			}
		}
	}
	d.publishRoutines(t.roomID)
}
