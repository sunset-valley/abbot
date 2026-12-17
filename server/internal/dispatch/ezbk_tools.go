package dispatch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/mcpremote"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// An ezBookkeeping connection passes its server's MCP tools through to the
// agents granted it, named ezbk_<tool>. Any grant gets every tool: reads run
// at once, and writes wait on an approval card until the owner approves.

const ezbkPrefix = "ezbk_"

// mcpToolsTTL is how long a connection's tool list is reused.
const mcpToolsTTL = 10 * time.Minute

// ezbkNote heads every ezBookkeeping tool's description.
const ezbkNote = "ezBookkeeping, the owner's bookkeeping. Add or change records only when the owner asked for that or confirmed it. "

// approvalNote ends the description of every tool that writes: the server
// holds the call for the owner's approval.
const approvalNote = " Calling it doesn't write yet: the owner sees a preview card with owner_summary and the arguments, and approves or rejects it; " +
	"only an approval writes. Call it once per record, then end your turn: whether the owner approved, and the result, arrives as their next message. " +
	"A dry_run call, where the tool has one, runs at once without a card."

// summaryProp is the argument a write tool gains for its approval card.
const summaryProp = "owner_summary"

// maxApprovals bounds the approval cards in one reply.
const maxApprovals = 10

type mcpToolList struct {
	tools []mcpremote.Tool
	at    time.Time
}

// remoteTools returns a connection's tools, from the cache when fresh. A
// refused token marks the connection for reconnecting.
func (d *Dispatcher) remoteTools(ctx context.Context, c store.AgentConnection) ([]mcpremote.Tool, error) {
	d.mu.Lock()
	cached, ok := d.mcpTools[c.ID]
	d.mu.Unlock()
	if ok && time.Since(cached.at) < mcpToolsTTL {
		return cached.tools, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tools, err := d.MCP.ListTools(ctx, c.Account, c.AccessToken)
	if err != nil {
		d.remoteFailed(ctx, c.ID, err)
		return nil, err
	}
	d.mu.Lock()
	d.mcpTools[c.ID] = mcpToolList{tools: tools, at: time.Now()}
	d.mu.Unlock()
	return tools, nil
}

func (d *Dispatcher) remoteFailed(ctx context.Context, connID string, err error) {
	if errors.Is(err, mcpremote.ErrUnauthorized) {
		_ = d.store.SetConnectionStatus(context.WithoutCancel(ctx), connID, store.ConnReconnect)
	}
	d.logger.Warn("mcp.remote_failed", "connection", connID, "error", err)
}

// ForgetRemoteTools drops a connection's cached tools, after its token or
// grants change.
func (d *Dispatcher) ForgetRemoteTools(connID string) {
	d.mu.Lock()
	delete(d.mcpTools, connID)
	d.mu.Unlock()
}

// ezbkConn returns the ezBookkeeping connection a turn uses: the first one
// granted, preferring a write grant (older grants may differ in level).
func ezbkConn(conns []store.AgentConnection) (store.AgentConnection, bool) {
	conns = ofKind(conns, store.ConnEzbk)
	if len(conns) == 0 {
		return store.AgentConnection{}, false
	}
	for _, c := range conns {
		if c.Access == store.AccessWrite {
			return c, true
		}
	}
	return conns[0], true
}

// ezbkTools lists the ezBookkeeping tools a turn gets. A server that can't be
// reached gives none, so the turn still runs.
func (d *Dispatcher) ezbkTools(ctx context.Context, conns []store.AgentConnection) []Tool {
	c, ok := ezbkConn(conns)
	if !ok || c.Status != store.ConnOK {
		return nil
	}
	tools, err := d.remoteTools(ctx, c)
	if err != nil {
		return nil
	}
	var out []Tool
	for _, t := range tools {
		in := t.InputSchema
		if in == nil {
			in = schema(map[string]any{})
		}
		desc := ezbkNote + t.Description
		if !t.ReadOnly() {
			in, desc = withSummary(in), desc+approvalNote
		}
		out = append(out, Tool{Name: ezbkPrefix + t.Name, Description: desc, InputSchema: in})
	}
	return out
}

// withSummary copies a tool's input schema and adds the required
// owner_summary argument.
func withSummary(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	props := map[string]any{}
	if p, ok := in["properties"].(map[string]any); ok {
		for k, v := range p {
			props[k] = v
		}
	}
	props[summaryProp] = strProp("one line for the owner's approval card, in the owner's language, saying what will be written, " +
		"such as \"Expense 129.59 USD · Shell · Car · Infini (USD)\"")
	out["type"], out["properties"] = "object", props
	var req []any
	switch r := in["required"].(type) {
	case []any:
		req = append(req, r...)
	case []string:
		for _, x := range r {
			req = append(req, x)
		}
	}
	out["required"] = append(req, summaryProp)
	return out
}

func (d *Dispatcher) ezbkTool(ctx context.Context, t *turn, conns []store.AgentConnection, name string, args json.RawMessage) (string, error) {
	c, ok := ezbkConn(conns)
	if !ok {
		return "", fmt.Errorf("unknown tool %q", name)
	}
	remote := strings.TrimPrefix(name, ezbkPrefix)
	tools, err := d.remoteTools(ctx, c)
	if err != nil {
		return "", err
	}
	write := true
	for _, rt := range tools {
		if rt.Name == remote {
			write = !rt.ReadOnly()
		}
	}
	if write && !dryRun(args) {
		return d.requestApproval(ctx, t, c, remote, args)
	}
	return d.runEzbk(ctx, c, remote, args)
}

// runEzbk calls a tool on a connection's server.
func (d *Dispatcher) runEzbk(ctx context.Context, c store.AgentConnection, tool string, args json.RawMessage) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	out, err := d.MCP.CallTool(ctx, c.Account, c.AccessToken, tool, args)
	if errors.Is(err, mcpremote.ErrUnauthorized) {
		d.remoteFailed(ctx, c.ID, err)
		d.ForgetRemoteTools(c.ID)
		return "", errors.New("ezBookkeeping refused the token; the owner must update it in Settings")
	}
	return out, err
}

// dryRun reports whether a call only validates.
func dryRun(args json.RawMessage) bool {
	var a struct {
		DryRun bool `json:"dry_run"`
	}
	return json.Unmarshal(args, &a) == nil && a.DryRun
}

// requestApproval holds a write for the owner: it shows an approval card in
// the turn's reply and tells the agent to wait.
func (d *Dispatcher) requestApproval(ctx context.Context, t *turn, c store.AgentConnection, tool string, args json.RawMessage) (string, error) {
	if t.messageID == "" {
		return "", errors.New("this turn has no message to show an approval card in")
	}
	var a map[string]json.RawMessage
	if err := json.Unmarshal(args, &a); err != nil || a == nil {
		return "", errors.New("invalid arguments")
	}
	var summary string
	_ = json.Unmarshal(a[summaryProp], &summary)
	summary = truncateRunes(oneLine(summary), 200)
	if summary == "" {
		return "", fmt.Errorf("give %s: one line for the owner saying what will be written", summaryProp)
	}
	delete(a, summaryProp)
	clean, _ := json.Marshal(a)
	msg, err := d.store.GetMessage(ctx, t.messageID)
	if err != nil {
		return "", err
	}
	n := 0
	for _, k := range msg.Cards {
		if k.Kind == store.CardApproval {
			n++
		}
	}
	if n >= maxApprovals {
		return "", fmt.Errorf("at most %d approvals per reply; end your turn and ask for the rest after", maxApprovals)
	}
	card := store.Card{
		ID: ids.New("card"), Kind: store.CardApproval, ConnectionID: c.ID, Account: c.Account, Title: "ezBookkeeping",
		Tool: tool, Args: clean, Summary: summary, Status: store.ApprovalPending,
	}
	msg, err = d.store.AddMessageCard(ctx, t.messageID, card)
	if err != nil {
		return "", err
	}
	d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: msg})
	return "Waiting for the owner's approval of: " + summary + ". Nothing is written yet. " +
		"Call this for any other records, then end your turn with at most a short line; the owner's decision arrives as their next message.", nil
}

// Errors of DecideCard the API reports to the owner.
var (
	ErrNotApprovalCard = errors.New("no such approval card")
	ErrBadEdit         = errors.New("invalid edit")
)

// applyEdits returns a card's arguments with the owner's edits, and a line
// per changed argument for the agent. An edit may change only an argument
// the card has, to a value of the same JSON kind (text, number or true/false).
func applyEdits(args json.RawMessage, edits map[string]json.RawMessage) (json.RawMessage, []string, error) {
	if len(edits) == 0 {
		return args, nil, nil
	}
	var a map[string]json.RawMessage
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, nil, err
	}
	kind := func(v json.RawMessage) string {
		var x any
		if json.Unmarshal(v, &x) != nil {
			return ""
		}
		switch x.(type) {
		case string:
			return "string"
		case float64:
			return "number"
		case bool:
			return "bool"
		}
		return ""
	}
	keys := make([]string, 0, len(edits))
	for k := range edits {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var changes []string
	for _, k := range keys {
		v := edits[k]
		old, ok := a[k]
		if !ok {
			return nil, nil, fmt.Errorf("%w: the card has no %s", ErrBadEdit, k)
		}
		if kind(old) == "" || kind(old) != kind(v) {
			return nil, nil, fmt.Errorf("%w: %s must stay a %s", ErrBadEdit, k, cmp.Or(kind(old), "value it can't be edited as"))
		}
		var was, now any
		_ = json.Unmarshal(old, &was)
		_ = json.Unmarshal(v, &now)
		if was == now {
			continue
		}
		a[k] = v
		changes = append(changes, fmt.Sprintf("%s: %v → %v", k, was, now))
	}
	if len(changes) == 0 {
		return args, nil, nil
	}
	out, err := json.Marshal(a)
	return out, changes, err
}

// DecideCard approves or rejects an approval card. An approval runs the held
// write with the connection, if the agent is still granted it. Either way
// the decision and the result are posted as the owner's message, which
// wakes the agent. An approval may carry the owner's edits to the card's
// arguments, which the write then uses. It returns that message.
func (d *Dispatcher) DecideCard(ctx context.Context, messageID, cardID string, approve bool, note string, edits map[string]json.RawMessage) (store.Message, error) {
	msg, err := d.store.GetMessage(ctx, messageID)
	if err != nil {
		return store.Message{}, err
	}
	var card store.Card
	for _, k := range msg.Cards {
		if k.ID == cardID && k.Kind == store.CardApproval {
			card = k
		}
	}
	if card.ID == "" {
		return store.Message{}, ErrNotApprovalCard
	}
	var changes []string
	if approve {
		args, ch, err := applyEdits(card.Args, edits)
		if err != nil {
			if !errors.Is(err, ErrBadEdit) {
				err = fmt.Errorf("%w: %v", ErrBadEdit, err)
			}
			return store.Message{}, err
		}
		card.Args, changes = args, ch
	}
	note = truncateRunes(strings.TrimSpace(note), 1000)
	status := store.ApprovalRejected
	if approve {
		status = store.ApprovalRunning
	}
	now := time.Now().UTC()
	updated, err := d.store.EditCard(ctx, messageID, cardID, func(k *store.Card) error {
		if k.Status != store.ApprovalPending {
			return store.ErrCardDecided
		}
		k.Status, k.DecidedAt = status, &now
		if approve {
			k.Args = card.Args
		} else {
			k.Note = note
		}
		return nil
	})
	if err != nil {
		return store.Message{}, err
	}
	d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: updated})

	var body string
	if !approve {
		body = "❌ Rejected: " + card.Summary
		if note != "" {
			body += "\n\n" + note
		}
	} else {
		result, runErr := d.runApproved(ctx, msg.AgentID, card)
		final, text := store.ApprovalDone, result
		if runErr != nil {
			final, text = store.ApprovalFailed, runErr.Error()
		}
		text = truncateRunes(text, 2000)
		if updated, err = d.store.EditCard(ctx, messageID, cardID, func(k *store.Card) error {
			k.Status, k.Result = final, text
			return nil
		}); err == nil {
			d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: updated})
		}
		if runErr != nil {
			body = "⚠️ Approved, but the write failed: " + card.Summary
		} else {
			body = "✅ Approved and recorded: " + card.Summary
		}
		if len(changes) > 0 {
			body += "\n\nThe owner edited it before approving, so what was written differs from that line:\n- " + strings.Join(changes, "\n- ")
		}
		body += "\n\n" + text
	}
	return d.postOwner(ctx, store.Message{RoomID: msg.RoomID, Body: body}, msg.AgentID, false)
}

// runApproved runs an approved write, if the agent is still granted the
// card's connection.
func (d *Dispatcher) runApproved(ctx context.Context, agentID string, card store.Card) (string, error) {
	conns, err := d.store.AgentConnections(ctx, agentID)
	if err != nil {
		return "", err
	}
	for _, c := range conns {
		if c.ID == card.ConnectionID {
			return d.runEzbk(ctx, c, card.Tool, card.Args)
		}
	}
	return "", errors.New("the agent no longer has access to this ezBookkeeping connection")
}
