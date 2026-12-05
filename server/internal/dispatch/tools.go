package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// EventNotesChanged tells clients a room's notes changed.
const EventNotesChanged = "notes.changed"

// ErrNoTurn means the turn is not running on the calling computer.
var ErrNoTurn = errors.New("this turn is not running on this computer")

// Tool is one tool of botd's bot MCP server, in the MCP tools/list shape.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func schema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

// maxNote bounds one note.
const maxNote = 2000

var noteTool = Tool{
	Name: "room_note",
	Description: "Add a note to this room's shared notes: a decision, finding or status worth keeping for the owner and every agent in the room, " +
		"now and in later conversations. One to a few sentences; state it plainly. Notes so far are in notes.md in the room memory folder.",
	InputSchema: schema(map[string]any{"text": strProp("the note, at most 2000 characters")}, "text"),
}

var (
	taskListTool = Tool{
		Name:        "task_list",
		Description: "List this room's task board: every task with its number, status, assignee, dependencies, detail and result.",
		InputSchema: schema(map[string]any{}),
	}
	taskCreateTool = Tool{
		Name: "task_create",
		Description: "Add a task to this room's board. A task assigned to a room member starts on its own once every task it depends on is done; " +
			"that agent is then woken with the task and the results of those tasks. Use it to split work across agents, " +
			"for example #1 research for one agent, then #2 the report for another that depends on #1.",
		InputSchema: schema(map[string]any{
			"title":      strProp("short title"),
			"detail":     strProp("what to do and what done means"),
			"assignee":   strProp("name of the room member who should do it; leave out to leave it unassigned"),
			"depends_on": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "numbers of the tasks that must be done first"},
		}, "title"),
	}
	taskUpdateTool = Tool{
		Name: "task_update",
		Description: "Change a task on this room's board. Mark your task done with a short result naming any files you made " +
			"(that hands the work on to the tasks waiting for it), or blocked with the reason in the result.",
		InputSchema: schema(map[string]any{
			"task":     map[string]any{"type": "integer", "description": "the task's number"},
			"status":   map[string]any{"type": "string", "enum": []string{"todo", "doing", "done", "blocked", "cancelled"}},
			"result":   strProp("required when done: what came of it, naming any files"),
			"assignee": strProp("name of the room member to hand it to; empty to unassign"),
			"detail":   strProp("new detail"),
		}, "task"),
	}
)

// toolTurn returns a running conversation turn (not a librarian job) of
// that computer, with its room.
func (d *Dispatcher) toolTurn(ctx context.Context, computerID, turnID string) (*turn, store.Room, error) {
	t := d.turnFor(computerID, turnID)
	if t == nil || t.wikiJob != "" {
		return nil, store.Room{}, ErrNoTurn
	}
	room, err := d.store.GetRoom(ctx, t.roomID)
	return t, room, err
}

// toolsFor lists the tools a turn in that conversation gets, with the
// connections it may use. A routine run gets only routine_update, for its
// own routine, ask_owner, the to-do tools, and the connection tools if the
// routine asks for them: tool definitions are sent with every model call. Every turn gets
// remote: ezBookkeeping's tools (when connected) and its agent's app tools.
func toolsFor(t *turn, room store.Room, conns []store.AgentConnection, remote []Tool) []Tool {
	if t.routine != "" {
		out := append([]Tool{routineUpdateTool, askTool}, todoTools...)
		return append(append(out, connectionTools(conns)...), remote...)
	}
	var out []Tool
	if !room.IsDM() {
		out = append(out, noteTool, taskListTool, taskCreateTool, taskUpdateTool)
	}
	out = append(out, askTool, routineListTool, routineCreateTool, routineUpdateTool, routineDeleteTool)
	out = append(out, todoTools...)
	return append(append(out, connectionTools(conns)...), remote...)
}

// extraTools are the tools beyond the built-in ones: a connected MCP
// server's (ezBookkeeping) and those of the apps the agent may use.
func (d *Dispatcher) extraTools(ctx context.Context, t *turn, conns []store.AgentConnection) []Tool {
	return append(d.ezbkTools(ctx, conns), d.appTools(ctx, t.agentID)...)
}

// TurnTools lists the bot tools of a running turn.
func (d *Dispatcher) TurnTools(ctx context.Context, computerID, turnID string) ([]Tool, error) {
	t, room, err := d.toolTurn(ctx, computerID, turnID)
	if err != nil {
		return nil, err
	}
	conns, err := d.turnConnections(ctx, t)
	if err != nil {
		return nil, err
	}
	return toolsFor(t, room, conns, d.extraTools(ctx, t, conns)), nil
}

// CallTool runs one bot tool for a running turn and returns its text result.
// An error is shown to the agent as the tool's error.
func (d *Dispatcher) CallTool(ctx context.Context, computerID, turnID, name string, args json.RawMessage) (string, error) {
	t, room, err := d.toolTurn(ctx, computerID, turnID)
	if err != nil {
		return "", err
	}
	if t.compact {
		return "", errors.New("tools are off while your context is compacted; reply with the summary")
	}
	conns, err := d.turnConnections(ctx, t)
	if err != nil {
		return "", err
	}
	offered := false
	for _, tool := range toolsFor(t, room, conns, d.extraTools(ctx, t, conns)) {
		offered = offered || tool.Name == name
	}
	if !offered {
		return "", fmt.Errorf("unknown tool %q", name)
	}
	agent, err := d.store.GetAgent(ctx, t.agentID)
	if err != nil {
		return "", err
	}
	switch name {
	case "room_note":
		var a struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(args, &a) != nil {
			return "", errors.New("invalid arguments")
		}
		text := strings.TrimSpace(a.Text)
		if text == "" || len([]rune(text)) > maxNote {
			return "", fmt.Errorf("text must be 1 to %d characters", maxNote)
		}
		n, err := d.store.AddNote(ctx, store.Note{RoomID: room.ID, AuthorKind: "agent", AgentID: agent.ID, AuthorName: agent.Name, Body: text})
		if err != nil {
			return "", err
		}
		d.hub.Publish(hub.Event{Type: EventNotesChanged, Data: map[string]string{"room_id": room.ID}})
		return "Saved the note (" + n.ID + ").", nil
	case "task_list":
		tasks, err := d.store.RoomTasks(ctx, room.ID)
		if err != nil {
			return "", err
		}
		names := d.agentNames(ctx)
		return store.TasksMarkdown(tasks, func(id string) string { return names[id] }), nil
	case "task_create":
		var a struct {
			Title     string `json:"title"`
			Detail    string `json:"detail"`
			Assignee  string `json:"assignee"`
			DependsOn []int  `json:"depends_on"`
		}
		if json.Unmarshal(args, &a) != nil {
			return "", errors.New("invalid arguments")
		}
		assignee, err := d.memberByName(ctx, room.ID, a.Assignee)
		if err != nil {
			return "", err
		}
		task, err := d.createTask(ctx, room, TaskInput{Title: a.Title, Detail: a.Detail, Assignee: assignee, Deps: a.DependsOn}, agent.Name, t)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Created #%d.", task.Num), nil
	case "task_update":
		var a struct {
			Task     int     `json:"task"`
			Status   *string `json:"status"`
			Result   *string `json:"result"`
			Assignee *string `json:"assignee"`
			Detail   *string `json:"detail"`
		}
		if json.Unmarshal(args, &a) != nil {
			return "", errors.New("invalid arguments")
		}
		p := TaskPatch{Status: a.Status, Result: a.Result, Detail: a.Detail}
		if a.Assignee != nil {
			id, err := d.memberByName(ctx, room.ID, *a.Assignee)
			if err != nil {
				return "", err
			}
			p.Assignee = &id
		}
		task, err := d.updateTask(ctx, room, a.Task, p, t)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Updated #%d: %s.", task.Num, task.Status), nil
	case "ask_owner":
		return d.askOwner(ctx, t, args)
	case "todo_add", "todo_list", "todo_done":
		return d.todoTool(ctx, t, room, agent, name, args)
	case "routine_list", "routine_create", "routine_update", "routine_delete":
		return d.routineTool(ctx, t, room, agent, name, args)
	}
	if strings.HasPrefix(name, "gmail_") {
		return d.gmailTool(ctx, t, agent.Name, ofKind(conns, store.ConnGmail), name, args)
	}
	if strings.HasPrefix(name, ezbkPrefix) {
		return d.ezbkTool(ctx, t, conns, name, args)
	}
	if strings.HasPrefix(name, rssPrefix) {
		return d.rssTool(ctx, agent, name, args)
	}
	if strings.HasPrefix(name, "calendar_") {
		return d.calendarTool(ctx, ofKind(conns, store.ConnCalendar), name, args)
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

// memberByName finds a room member by name (with or without @); empty
// means nobody.
func (d *Dispatcher) memberByName(ctx context.Context, roomID, name string) (string, error) {
	name = strings.TrimPrefix(strings.TrimSpace(name), "@")
	if name == "" {
		return "", nil
	}
	agents, err := d.store.RoomAgents(ctx, roomID)
	if err != nil {
		return "", err
	}
	for _, a := range agents {
		if strings.EqualFold(a.Name, name) {
			return a.ID, nil
		}
	}
	return "", fmt.Errorf("%s is not a member of this room", name)
}

// PublishNotes tells clients a room's notes changed.
func (d *Dispatcher) PublishNotes(roomID string) {
	d.hub.Publish(hub.Event{Type: EventNotesChanged, Data: map[string]string{"room_id": roomID}})
}
