package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/store"
)

func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

var routineFields = map[string]any{
	"name":   strProp("short name, such as Morning brief"),
	"prompt": strProp("the job, written as an instruction to yourself; each run sees only this and the state, not the conversation"),
	"cron": strProp("five-field cron schedule in tz: minute hour day-of-month month day-of-week, " +
		"for example \"0 8 * * *\" (every day 08:00), \"0 8 * * 1-5\" (weekdays 08:00), \"0 */4 * * *\" (every 4 hours)"),
	"at": strProp("instead of cron, a single run at this local time in tz: YYYY-MM-DD HH:MM, or after a delay from now: " +
		"\"in 5m\", \"in 2h30m\"; the routine turns itself off after it"),
	"tz":      strProp("IANA time zone such as Asia/Shanghai; leave out for the owner's"),
	"browser": boolProp("give runs the browser tools; turn on only when the job needs a web page, since tools cost tokens on every call"),
	"connections": boolProp("give runs your connection tools (Gmail, Google Calendar); turn on only when the job uses mail or the calendar, " +
		"such as a daily summary of the owner's day or tomorrow's agenda, since tools cost tokens on every call"),
	"remember": boolProp("let the librarian file the reports in the wiki; off by default"),
	"missed": map[string]any{"type": "string", "enum": []string{store.MissedSkip, store.MissedOnce},
		"description": "when your computer was offline at a run time: skip it (default), or run once on reconnect if under 12 hours late"},
}

func routineSchema(extra map[string]any, required ...string) map[string]any {
	props := map[string]any{}
	for k, v := range routineFields {
		props[k] = v
	}
	for k, v := range extra {
		props[k] = v
	}
	return schema(props, required...)
}

var (
	routineListTool = Tool{
		Name:        "routine_list",
		Description: "List your routines in this conversation: name, schedule, next run, options and state.",
		InputSchema: schema(map[string]any{}),
	}
	routineCreateTool = Tool{
		Name: "routine_create",
		Description: "Create a routine: you are woken on a schedule in this conversation, in a fresh session that sees only the routine's prompt and its state, " +
			"and post a short report (or nothing when there is nothing new). Use it when the owner asks for something recurring or later " +
			"(\"every weekday at 8, check …\", \"remind me tomorrow at 9\"). It returns the next run times: tell them to the owner.",
		InputSchema: routineSchema(nil, "name", "prompt"),
	}
	routineUpdateTool = Tool{
		Name: "routine_update",
		Description: "Change one of your routines in this conversation. During a run, save the state the next run needs here " +
			"(what you reported, item IDs, a date; at most 2000 characters).",
		InputSchema: routineSchema(map[string]any{
			"routine": strProp("the routine's name or ID"),
			"state":   strProp("what the next run needs to tell what is new, at most 2000 characters; replaces the old state"),
			"enabled": boolProp("false pauses the routine, true resumes it"),
		}, "routine"),
	}
	routineDeleteTool = Tool{
		Name:        "routine_delete",
		Description: "Delete one of your routines in this conversation.",
		InputSchema: schema(map[string]any{"routine": strProp("the routine's name or ID")}, "routine"),
	}
)

func describeRoutine(r store.Routine, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s): %s", r.Name, r.ID, DescribeSchedule(r))
	if !r.Enabled {
		b.WriteString(", paused")
	} else if runs := NextRuns(r, now, 1); len(runs) > 0 {
		b.WriteString(", next " + formatRuns(runs, r.TZ))
	}
	if r.Browser {
		b.WriteString(", browser on")
	}
	if r.Connections {
		b.WriteString(", connections on")
	}
	if r.Remember {
		b.WriteString(", remembered in the wiki")
	}
	b.WriteString("\nPrompt: " + r.Prompt)
	if r.State != "" {
		b.WriteString("\nState: " + r.State)
	}
	return b.String()
}

// routineTool runs a routine tool for a turn. Agents only see and change
// routines that wake themselves in the turn's conversation; a routine run
// only its own routine.
func (d *Dispatcher) routineTool(ctx context.Context, t *turn, room store.Room, agent store.Agent, name string, args json.RawMessage) (string, error) {
	now := time.Now()
	var a struct {
		RoutineInput
		Routine string `json:"routine"`
	}
	if len(args) > 0 && json.Unmarshal(args, &a) != nil {
		return "", errors.New("invalid arguments")
	}
	find := func() (store.Routine, error) {
		ref := a.Routine
		if t.routine != "" {
			ref = t.routine // a run changes its own routine, whatever name it gives
		}
		r, err := d.store.FindRoutine(ctx, agent.ID, room.ID, ref)
		if errors.Is(err, store.ErrNotFound) {
			return r, fmt.Errorf("you have no routine %q in this conversation", ref)
		}
		if err == nil && t.routine != "" && r.ID != t.routine {
			return r, errors.New("during a run you can only change the routine that is running")
		}
		return r, err
	}
	switch name {
	case "routine_list":
		rs, err := d.store.AgentRoutines(ctx, agent.ID, room.ID)
		if err != nil {
			return "", err
		}
		if len(rs) == 0 {
			return "You have no routines in this conversation.", nil
		}
		parts := make([]string, len(rs))
		for i, r := range rs {
			parts[i] = describeRoutine(r, now)
		}
		return strings.Join(parts, "\n\n"), nil
	case "routine_create":
		if a.State != nil && strings.TrimSpace(*a.State) == "" {
			a.State = nil
		}
		r, err := d.CreateRoutine(ctx, room.ID, agent.ID, agent.ID, a.RoutineInput, now)
		if err != nil {
			return "", err
		}
		d.postSystem(ctx, room.ID, fmt.Sprintf("@%s created the routine %s: %s.", agent.Name, r.Name, DescribeSchedule(r)), store.Card{
			ID: ids.New("card"), Kind: store.CardRoutine, RoutineID: r.ID, AgentID: agent.ID,
			Title: r.Name, Summary: r.Prompt, Cron: r.Cron, At: r.At, TZ: r.TZ,
		})
		return fmt.Sprintf("Created %s. Next runs: %s.", r.Name, formatRuns(NextRuns(r, now, 3), r.TZ)), nil
	case "routine_update":
		r, err := find()
		if err != nil {
			return "", err
		}
		r, err = d.UpdateRoutine(ctx, r.ID, a.RoutineInput, now)
		if err != nil {
			return "", err
		}
		if a.onlyState() {
			return "Saved the state.", nil
		}
		d.postSystem(ctx, room.ID, fmt.Sprintf("@%s changed the routine %s: %s%s.", agent.Name, r.Name, DescribeSchedule(r), pausedNote(r)))
		if !r.Enabled {
			return "Updated " + r.Name + "; it is paused.", nil
		}
		return fmt.Sprintf("Updated %s. Next runs: %s.", r.Name, formatRuns(NextRuns(r, now, 3), r.TZ)), nil
	case "routine_delete":
		r, err := find()
		if err != nil {
			return "", err
		}
		if err := d.DeleteRoutine(ctx, r.ID); err != nil {
			return "", err
		}
		d.postSystem(ctx, room.ID, fmt.Sprintf("@%s deleted the routine %s.", agent.Name, r.Name))
		return "Deleted " + r.Name + ".", nil
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func pausedNote(r store.Routine) string {
	if r.Enabled {
		return ""
	}
	return ", paused"
}
