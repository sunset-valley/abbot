package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// defaultAutoTurns caps the turns a room starts on its own between two owner
// messages.
const defaultAutoTurns = 20

func (d *Dispatcher) autoTurns() int {
	if d.AutoTurns > 0 {
		return d.AutoTurns
	}
	return defaultAutoTurns
}

// Limits on task text.
const (
	maxTaskTitle  = 200
	maxTaskDetail = 4000
	maxTaskResult = 4000
)

// postSystem saves and announces a system message in a room. The web app
// notifies the owner of system messages; Slack mirrors them.
func (d *Dispatcher) postSystem(ctx context.Context, roomID, text string, cards ...store.Card) {
	m, err := d.store.InsertMessage(ctx, store.Message{
		RoomID: roomID, AuthorKind: "system", AuthorName: "system", Body: text, Status: store.StatusComplete,
	})
	if err != nil {
		d.logger.Error("dispatch.system_message_failed", "room_id", roomID, "error", err)
		return
	}
	// Cards go on before the message is published, so it never shows
	// without them.
	for _, c := range cards {
		if m, err = d.store.AddMessageCard(ctx, m.ID, c); err != nil {
			d.logger.Error("dispatch.system_card_failed", "room_id", roomID, "error", err)
			return
		}
	}
	d.hub.Publish(hub.Event{Type: EventMessageCreated, Data: m})
}

func (d *Dispatcher) publishTasks(roomID string) {
	d.hub.Publish(hub.Event{Type: EventTasksChanged, Data: map[string]string{"room_id": roomID}})
}

func (d *Dispatcher) unqueue(ids []string) {
	if len(ids) == 0 {
		return
	}
	d.mu.Lock()
	for _, id := range ids {
		delete(d.queued, id)
	}
	d.mu.Unlock()
}

// ---- Waking ready tasks ----

// ready reports whether a task can start: todo, assigned to a member, and
// every task it depends on done.
func ready(t store.Task, byNum map[int]store.Task, members map[string]store.Agent) bool {
	if t.Status != store.TaskTodo || t.AssigneeID == "" {
		return false
	}
	if _, ok := members[t.AssigneeID]; !ok {
		return false
	}
	for _, n := range t.Deps {
		if dep, ok := byNum[n]; !ok || dep.Status != store.TaskDone {
			return false
		}
	}
	return true
}

// WakeReady hands every ready task of the room to its assignee: a system
// message, then a wake (merged into the agent's waiting turn, if any). A task
// whose assignee's computer is offline waits for it to reconnect. A paused
// room wakes nobody until the owner writes.
func (d *Dispatcher) WakeReady(ctx context.Context, roomID string) {
	d.wakeReady(ctx, roomID, nil)
}

// wakeReady is WakeReady; from is the running turn whose tool call made the
// tasks ready, if any: it remembers whom it handed a task to.
func (d *Dispatcher) wakeReady(ctx context.Context, roomID string, from *turn) {
	room, err := d.store.GetRoom(ctx, roomID)
	if err != nil || room.IsDM() || room.Archived {
		return
	}
	if ok, err := d.store.RoomPaused(ctx, roomID); err != nil || ok {
		return
	}
	tasks, err := d.store.RoomTasks(ctx, roomID)
	if err != nil {
		return
	}
	agents, err := d.store.RoomAgents(ctx, roomID)
	if err != nil {
		return
	}
	members := map[string]store.Agent{}
	for _, a := range agents {
		members[a.ID] = a
	}
	byNum := map[int]store.Task{}
	for _, t := range tasks {
		byNum[t.Num] = t
	}
	for _, t := range tasks {
		if !ready(t, byNum, members) {
			continue
		}
		agent := members[t.AssigneeID]
		d.mu.Lock()
		if d.queued[t.ID] {
			d.mu.Unlock()
			continue
		}
		_, online := d.conns[agent.ComputerID]
		if !online {
			d.mu.Unlock()
			d.taskWaitOffline(ctx, room, agent, []string{t.ID})
			continue
		}
		d.queued[t.ID] = true
		delete(d.offlineNoted, t.ID)
		if from != nil {
			if from.handed == nil {
				from.handed = map[string]bool{}
			}
			from.handed[agent.ID] = true
		}
		d.mu.Unlock()
		d.postSystem(ctx, room.ID, fmt.Sprintf("#%d → @%s: %s", t.Num, agent.Name, t.Title))
		d.wakeAgent(agent.ID, room.ID, wake{hop: 1, auto: true, tasks: []string{t.ID}})
	}
}

// wakeAllReady wakes ready tasks in every room, after a computer reconnects.
func (d *Dispatcher) wakeAllReady(ctx context.Context) {
	rooms, err := d.store.RoomsWithOpenTasks(ctx)
	if err != nil {
		return
	}
	for _, id := range rooms {
		d.WakeReady(ctx, id)
	}
}

// hasLiveTask reports whether any of the tasks still waits for the agent.
func (d *Dispatcher) hasLiveTask(ctx context.Context, ids []string, agentID string) bool {
	for _, id := range ids {
		if t, err := d.store.GetTaskByID(ctx, id); err == nil && t.Status == store.TaskTodo && t.AssigneeID == agentID {
			return true
		}
	}
	return false
}

// taskWaitOffline announces, once, that ready tasks wait for their
// assignee's computer.
func (d *Dispatcher) taskWaitOffline(ctx context.Context, room store.Room, agent store.Agent, ids []string) {
	for _, id := range ids {
		d.mu.Lock()
		noted := d.offlineNoted[id]
		d.offlineNoted[id] = true
		delete(d.queued, id)
		d.mu.Unlock()
		if noted {
			continue
		}
		if t, err := d.store.GetTaskByID(ctx, id); err == nil {
			d.postSystem(ctx, room.ID, fmt.Sprintf("#%d is ready and waits for @%s's computer to come online.", t.Num, agent.Name))
		}
	}
}

// taskPrompt marks the turn's tasks doing and describes them, and in a new
// session the open tasks of the board.
func (d *Dispatcher) taskPrompt(ctx context.Context, t *turn, room store.Room, agent store.Agent, fresh bool) string {
	var b strings.Builder
	all, err := d.store.RoomTasks(ctx, room.ID)
	if err != nil {
		return ""
	}
	byNum := map[int]store.Task{}
	for _, task := range all {
		byNum[task.Num] = task
	}
	names := d.agentNames(ctx)
	if fresh {
		var open []string
		for _, task := range all {
			if task.Open() {
				open = append(open, "#"+strconv.Itoa(task.Num)+" "+task.Title+" ("+task.Status+", "+assigneeLabel(task, names)+")")
			}
		}
		if len(open) > 0 {
			b.WriteString("\nOpen tasks on the room's board:\n- " + strings.Join(open, "\n- ") + "\n")
		}
	}
	var mine []store.Task
	for _, id := range t.tasks {
		task, err := d.store.GetTaskByID(ctx, id)
		if err != nil || task.RoomID != room.ID || task.Status != store.TaskTodo || task.AssigneeID != agent.ID {
			continue
		}
		task.Status = store.TaskDoing
		task.TurnID = t.id
		task.Error = ""
		if task, err = d.store.SaveTask(ctx, task); err == nil {
			mine = append(mine, task)
		}
	}
	d.unqueue(t.tasks)
	t.tasks = nil
	if len(mine) == 0 {
		return b.String()
	}
	d.publishTasks(room.ID)
	for _, task := range mine {
		fmt.Fprintf(&b, "\nYou are working on task #%d: %s\n", task.Num, task.Title)
		if detail := strings.TrimSpace(task.Detail); detail != "" {
			b.WriteString("Detail: " + detail + "\n")
		}
		for _, n := range task.Deps {
			dep := byNum[n]
			fmt.Fprintf(&b, "Result of #%d %s (by %s): %s\n", n, dep.Title, assigneeLabel(dep, names), strings.TrimSpace(dep.Result))
		}
	}
	if BotTools(agent.Provider) {
		b.WriteString("When you finish a task, call task_update with status done and a short result naming any files you made; " +
			"if you cannot do it, set status blocked and say why in the result.\n")
	} else {
		b.WriteString("Your reply is the task's result: say briefly what you did and name any files you made. " +
			"If you cannot do it, start your reply with " + blockedPrefix + " and say why.\n")
	}
	return b.String()
}

func assigneeLabel(t store.Task, names map[string]string) string {
	if t.AssigneeID == "" {
		return "unassigned"
	}
	if n := names[t.AssigneeID]; n != "" {
		return "@" + n
	}
	return "unassigned"
}

func (d *Dispatcher) agentNames(ctx context.Context) map[string]string {
	out := map[string]string{}
	if agents, err := d.store.ListAgents(ctx); err == nil {
		for _, a := range agents {
			out[a.ID] = a.Name
		}
	}
	return out
}

// BotTools reports whether agents on the provider get Abbot's tools (room
// notes, tasks, routines, connections, the browser). botd gives agy turns
// none, so their prompts leave those tools out and their reply settles
// their tasks.
func BotTools(provider string) bool { return provider != "agy" }

// blockedPrefix starts the reply of an agent without task tools that cannot
// do its task.
const blockedPrefix = "BLOCKED:"

// tasksAfterTurn handles the turn's tasks still marked doing: a failed turn
// blocks them. After a finished one, an agent without task tools has its
// reply taken as the result; any other agent is said not to have updated
// them.
func (d *Dispatcher) tasksAfterTurn(ctx context.Context, t *turn, failure, reply string) {
	tasks, err := d.store.TurnTasks(ctx, t.id)
	if err != nil {
		return
	}
	agent, _ := d.store.GetAgent(ctx, t.agentID)
	changed := false
	for _, task := range tasks {
		if task.Status != store.TaskDoing {
			continue
		}
		if failure != "" {
			task.Status = store.TaskBlocked
			task.Error = failure
			if _, err := d.store.SaveTask(ctx, task); err == nil {
				changed = true
				d.postSystem(ctx, t.roomID, fmt.Sprintf("#%d is blocked: @%s's reply failed (%s).", task.Num, agent.Name, failure))
			}
			continue
		}
		if !BotTools(agent.Provider) && d.settleByReply(ctx, t, task, reply) {
			continue
		}
		d.postSystem(ctx, t.roomID, fmt.Sprintf("@%s finished without updating #%d.", agent.Name, task.Num))
	}
	if changed {
		d.publishTasks(t.roomID)
	}
}

// settleByReply marks the task done with the reply as its result, or
// blocked when the reply starts with blockedPrefix. It reports whether the
// task changed.
func (d *Dispatcher) settleByReply(ctx context.Context, t *turn, task store.Task, reply string) bool {
	reply = strings.TrimSpace(reply)
	if reply == "" {
		return false
	}
	room, err := d.store.GetRoom(ctx, t.roomID)
	if err != nil {
		return false
	}
	status := store.TaskDone
	if rest, ok := strings.CutPrefix(reply, blockedPrefix); ok {
		status, reply = store.TaskBlocked, strings.TrimSpace(rest)
	}
	if r := []rune(reply); len(r) > maxTaskResult {
		reply = string(r[:maxTaskResult-1]) + "…"
	}
	_, err = d.updateTask(ctx, room, task.Num, TaskPatch{Status: &status, Result: &reply}, t)
	if err != nil {
		d.logger.Warn("dispatch.task_settle_failed", "turn_id", t.id, "task", task.Num, "error", err)
	}
	return err == nil
}

// ---- Creating and updating tasks ----

// TaskInput creates a task; Assignee is an agent ID.
type TaskInput struct {
	Title    string
	Detail   string
	Assignee string
	Deps     []int
}

// TaskPatch changes a task; nil fields stay.
type TaskPatch struct {
	Title    *string
	Detail   *string
	Assignee *string // agent ID; "" unassigns
	Status   *string
	Deps     *[]int
	Result   *string
}

// TaskError is a refused change, with a message for the owner or agent.
type TaskError struct{ Msg string }

func (e TaskError) Error() string { return e.Msg }

func refuse(format string, args ...any) error { return TaskError{fmt.Sprintf(format, args...)} }

func (d *Dispatcher) checkTask(ctx context.Context, room store.Room, t store.Task, all []store.Task) error {
	if room.IsDM() {
		return refuse("a direct message has no task board")
	}
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" || len([]rune(t.Title)) > maxTaskTitle {
		return refuse("the title must be 1 to %d characters", maxTaskTitle)
	}
	if len([]rune(t.Detail)) > maxTaskDetail || len([]rune(t.Result)) > maxTaskResult {
		return refuse("detail and result are limited to %d characters each", maxTaskDetail)
	}
	if !store.ValidTaskStatus(t.Status) {
		return refuse("status must be todo, doing, done, blocked or cancelled")
	}
	if t.Status == store.TaskDone && strings.TrimSpace(t.Result) == "" {
		return refuse("a task marked done needs a result")
	}
	if t.AssigneeID != "" {
		in, err := d.store.AgentInRoom(ctx, room.ID, t.AssigneeID)
		if err != nil {
			return err
		}
		if !in {
			return refuse("the assignee is not a member of this room")
		}
	}
	nums := map[int]bool{}
	for _, other := range all {
		nums[other.Num] = true
	}
	for _, n := range t.Deps {
		if n == t.Num || !nums[n] {
			return refuse("#%d is not another task on this board", n)
		}
	}
	if store.DepCycle(all, t.Num, t.Deps) {
		return refuse("those dependencies would make a cycle")
	}
	return nil
}

// CreateTask adds a task to a room's board and wakes it if ready. by names
// who created it ("owner" or the agent's name).
func (d *Dispatcher) CreateTask(ctx context.Context, room store.Room, in TaskInput, by string) (store.Task, error) {
	return d.createTask(ctx, room, in, by, nil)
}

// createTask is CreateTask; from is the turn whose tool call creates it.
func (d *Dispatcher) createTask(ctx context.Context, room store.Room, in TaskInput, by string, from *turn) (store.Task, error) {
	all, err := d.store.RoomTasks(ctx, room.ID)
	if err != nil {
		return store.Task{}, err
	}
	deps := slices.Compact(slices.Sorted(slices.Values(in.Deps)))
	t := store.Task{RoomID: room.ID, Title: strings.TrimSpace(in.Title), Detail: strings.TrimSpace(in.Detail), AssigneeID: in.Assignee,
		Status: store.TaskTodo, Deps: deps, CreatedBy: by, Num: -1}
	if err := d.checkTask(ctx, room, t, all); err != nil {
		return store.Task{}, err
	}
	t, err = d.store.CreateTask(ctx, t)
	if err != nil {
		return store.Task{}, err
	}
	d.publishTasks(room.ID)
	d.wakeReady(ctx, room.ID, from)
	return t, nil
}

// UpdateTask changes a task, then hands off: tasks that became ready wake,
// and the owner hears when the whole board is done.
func (d *Dispatcher) UpdateTask(ctx context.Context, room store.Room, num int, p TaskPatch) (store.Task, error) {
	return d.updateTask(ctx, room, num, p, nil)
}

// updateTask is UpdateTask; from is the turn whose tool call changes it.
func (d *Dispatcher) updateTask(ctx context.Context, room store.Room, num int, p TaskPatch, from *turn) (store.Task, error) {
	all, err := d.store.RoomTasks(ctx, room.ID)
	if err != nil {
		return store.Task{}, err
	}
	idx := slices.IndexFunc(all, func(t store.Task) bool { return t.Num == num })
	if idx < 0 {
		return store.Task{}, refuse("there is no task #%d", num)
	}
	before := all[idx]
	t := before
	if p.Title != nil {
		t.Title = strings.TrimSpace(*p.Title)
	}
	if p.Detail != nil {
		t.Detail = strings.TrimSpace(*p.Detail)
	}
	if p.Assignee != nil {
		t.AssigneeID = *p.Assignee
	}
	if p.Status != nil {
		t.Status = *p.Status
	}
	if p.Deps != nil {
		t.Deps = slices.Compact(slices.Sorted(slices.Values(*p.Deps)))
	}
	if p.Result != nil {
		t.Result = strings.TrimSpace(*p.Result)
	}
	if t.Status != store.TaskBlocked {
		t.Error = ""
	}
	if t.Status == store.TaskTodo {
		t.TurnID = "" // back on the board: a new wake picks it up
	}
	if err := d.checkTask(ctx, room, t, all); err != nil {
		return store.Task{}, err
	}
	if t, err = d.store.SaveTask(ctx, t); err != nil {
		return store.Task{}, err
	}
	all[idx] = t
	d.publishTasks(room.ID)
	if before.Open() && !t.Open() && !slices.ContainsFunc(all, store.Task.Open) {
		d.postSystem(ctx, room.ID, fmt.Sprintf("All %d tasks on the board are done.", len(all)))
	}
	d.wakeReady(ctx, room.ID, from)
	return t, nil
}

// IsTaskError reports a refused change.
func IsTaskError(err error) bool {
	var te TaskError
	return errors.As(err, &te)
}
