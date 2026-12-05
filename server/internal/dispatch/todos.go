package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// EventTodosChanged announces a to-do added, closed or reopened; its data
// is the to-do.
const EventTodosChanged = "todos.changed"

// Limits on to-dos.
const (
	maxTodoTitle   = 120
	maxTodoDetail  = 1000
	maxTodoNote    = 300
	maxTodosPerRun = 5
)

var todoAddTool = Tool{
	Name: "todo_add",
	Description: "Add a to-do to the owner's list: something only the owner can do themselves, such as replying to someone, " +
		"paying or fixing a bill, signing, or checking a security alert. It shows as a checkbox card in your reply and stays on " +
		"their list until they tick it or you close it. Not for things you can do yourself, routine news or FYIs. " +
		"Call todo_list first and don't add one that is already open; the result lists the open ones too. " +
		"Your reply needn't repeat the card.",
	InputSchema: schema(map[string]any{
		"title":  strProp(fmt.Sprintf("what the owner should do, as a short imperative, such as \"Reply to May Hao about MX-19374\"; at most %d characters", maxTodoTitle)),
		"detail": strProp(fmt.Sprintf("optional: the context they need, such as who, when and where; at most %d characters", maxTodoDetail)),
	}, "title"),
}

var todoListTool = Tool{
	Name:        "todo_list",
	Description: "List the owner's open to-dos, from you and other agents, with their ids. Check it before adding one, and to see whether something you found resolves one.",
	InputSchema: schema(map[string]any{}),
}

var todoDoneTool = Tool{
	Name: "todo_done",
	Description: "Close one of the owner's open to-dos when you see it is resolved, such as a payment confirmation for a bill to pay " +
		"or the owner's reply already sent. Say how you know in the note. The owner can reopen it.",
	InputSchema: schema(map[string]any{
		"id":   strProp("the to-do's id, from todo_list"),
		"note": strProp(fmt.Sprintf("how you know it is resolved, one line, at most %d characters", maxTodoNote)),
	}, "id", "note"),
}

// todoTools are given to every turn, routine runs included: a patrol is
// where most to-dos come from.
var todoTools = []Tool{todoAddTool, todoListTool, todoDoneTool}

// sameTodo matches titles that differ only in case and spacing.
func sameTodo(a, b string) bool {
	return strings.EqualFold(oneLine(a), oneLine(b))
}

func (d *Dispatcher) publishTodo(t store.Todo) {
	d.hub.Publish(hub.Event{Type: EventTodosChanged, Data: t})
}

// todosText lists open to-dos for an agent.
func (d *Dispatcher) todosText(ctx context.Context, todos []store.Todo) string {
	if len(todos) == 0 {
		return "The owner has no open to-dos."
	}
	names := d.agentNames(ctx)
	var b strings.Builder
	b.WriteString("The owner's open to-dos:")
	for _, t := range todos {
		fmt.Fprintf(&b, "\n- %s · %s", t.ID, t.Title)
		var from []string
		if n := names[t.AgentID]; n != "" {
			from = append(from, "from "+n)
		}
		from = append(from, "added "+t.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"))
		fmt.Fprintf(&b, " (%s)", strings.Join(from, ", "))
		if t.Detail != "" {
			fmt.Fprintf(&b, "\n  %s", truncateRunes(oneLine(t.Detail), 200))
		}
	}
	return b.String()
}

func (d *Dispatcher) todoTool(ctx context.Context, t *turn, room store.Room, agent store.Agent, name string, args json.RawMessage) (string, error) {
	switch name {
	case "todo_list":
		open, err := d.store.OpenTodos(ctx)
		if err != nil {
			return "", err
		}
		return d.todosText(ctx, open), nil
	case "todo_add":
		var a struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
		}
		if json.Unmarshal(args, &a) != nil {
			return "", errors.New("invalid arguments")
		}
		title := oneLine(a.Title)
		detail := strings.TrimSpace(a.Detail)
		if title == "" || len([]rune(title)) > maxTodoTitle {
			return "", fmt.Errorf("title must be 1 to %d characters", maxTodoTitle)
		}
		if len([]rune(detail)) > maxTodoDetail {
			return "", fmt.Errorf("detail must be at most %d characters", maxTodoDetail)
		}
		open, err := d.store.OpenTodos(ctx)
		if err != nil {
			return "", err
		}
		for _, o := range open {
			if sameTodo(o.Title, title) {
				// A repeat adds no card, so a patrol that finds the same
				// thing again stays quiet.
				return fmt.Sprintf("Already on the owner's list as %s; nothing added. Don't mention it again unless something changed.\n\n%s",
					o.ID, d.todosText(ctx, open)), nil
			}
		}
		var msg store.Message
		if t.messageID != "" {
			if msg, err = d.store.GetMessage(ctx, t.messageID); err != nil {
				return "", err
			}
			n := 0
			for _, c := range msg.Cards {
				if c.Kind == store.CardTodo {
					n++
				}
			}
			if n >= maxTodosPerRun {
				return "", fmt.Errorf("at most %d to-dos per reply", maxTodosPerRun)
			}
		}
		todo, err := d.store.CreateTodo(ctx, store.Todo{
			Title: title, Detail: detail, RoomID: room.ID, AgentID: agent.ID, MessageID: t.messageID,
		})
		if err != nil {
			return "", err
		}
		// The to-do goes out before the card that shows it, so the card
		// never finds it missing from the list.
		d.publishTodo(todo)
		if t.messageID != "" {
			card := store.Card{ID: ids.New("card"), Kind: store.CardTodo, TodoID: todo.ID, Title: title, Summary: detail}
			if msg, err = d.store.AddMessageCard(ctx, t.messageID, card); err != nil {
				return "", err
			}
			d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: msg})
		}
		return fmt.Sprintf("Added %s to the owner's list; it shows as a card in your reply.\n\n%s",
			todo.ID, d.todosText(ctx, append(open, todo))), nil
	case "todo_done":
		var a struct {
			ID   string `json:"id"`
			Note string `json:"note"`
		}
		if json.Unmarshal(args, &a) != nil {
			return "", errors.New("invalid arguments")
		}
		note := oneLine(a.Note)
		if note == "" || len([]rune(note)) > maxTodoNote {
			return "", fmt.Errorf("note must be 1 to %d characters", maxTodoNote)
		}
		cur, err := d.store.GetTodo(ctx, strings.TrimSpace(a.ID))
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("no to-do %q; see todo_list", a.ID)
		}
		if err != nil {
			return "", err
		}
		if cur.Status != store.TodoOpen {
			return fmt.Sprintf("%s is already closed (%s).", cur.ID, cur.Status), nil
		}
		todo, err := d.store.SetTodoStatus(ctx, cur.ID, store.TodoDone, agent.Name, note)
		if err != nil {
			return "", err
		}
		d.publishTodo(todo)
		return fmt.Sprintf("Closed %s: %s.", todo.ID, todo.Title), nil
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

// ErrBadTodoStatus reports a status the owner can't set.
var ErrBadTodoStatus = errors.New("status must be open, done or dismissed")

// SetTodo is the owner ticking, dismissing or reopening a to-do.
func (d *Dispatcher) SetTodo(ctx context.Context, id, status string) (store.Todo, error) {
	if !store.ValidTodoStatus(status) {
		return store.Todo{}, ErrBadTodoStatus
	}
	cur, err := d.store.GetTodo(ctx, id)
	if err != nil {
		return store.Todo{}, err
	}
	if cur.Status == status {
		return cur, nil
	}
	todo, err := d.store.SetTodoStatus(ctx, id, status, "owner", "")
	if err != nil {
		return store.Todo{}, err
	}
	d.publishTodo(todo)
	return todo, nil
}
