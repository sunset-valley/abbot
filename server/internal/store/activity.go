package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// AddTurnTool records that a turn used a tool (each name once).
func (s *Store) AddTurnTool(ctx context.Context, turnID, name string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE turns SET tools = json_insert(tools, '$[#]', ?)
		WHERE id = ? AND NOT EXISTS (SELECT 1 FROM json_each(turns.tools) WHERE value = ?)`, name, turnID, name)
	return err
}

// TurnRecord is one agent turn, for the activity log.
type TurnRecord struct {
	ID         string          `json:"id"`
	RoomID     string          `json:"room_id"`
	AgentID    string          `json:"agent_id"`
	MessageID  string          `json:"message_id"`
	Status     string          `json:"status"`
	Usage      json.RawMessage `json:"usage"`
	Tools      []string        `json:"tools"`
	CreatedAt  time.Time       `json:"created_at"`
	FinishedAt *time.Time      `json:"finished_at"`
}

// ListTurns returns recent turns, newest first, optionally of one agent.
func (s *Store) ListTurns(ctx context.Context, agentID string, limit int) ([]TurnRecord, error) {
	q := `SELECT id, room_id, agent_id, message_id, status, usage, tools, created_at, finished_at FROM turns`
	var args []any
	if agentID != "" {
		q += ` WHERE agent_id = ?`
		args = append(args, agentID)
	}
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY created_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TurnRecord{}
	for rows.Next() {
		var t TurnRecord
		var usage, tools, created string
		var finished sql.NullString
		if err := rows.Scan(&t.ID, &t.RoomID, &t.AgentID, &t.MessageID, &t.Status, &usage, &tools, &created, &finished); err != nil {
			return nil, err
		}
		t.Usage = json.RawMessage(usage)
		if json.Unmarshal([]byte(tools), &t.Tools) != nil || t.Tools == nil {
			t.Tools = []string{}
		}
		t.CreatedAt = parseTime(created)
		if finished.Valid {
			f := parseTime(finished.String)
			t.FinishedAt = &f
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// AgentUsage totals an agent's turns. Token counts come from the providers'
// usage reports, which all name input_tokens and output_tokens.
type AgentUsage struct {
	AgentID      string     `json:"agent_id"`
	Turns        int        `json:"turns"`
	Failed       int        `json:"failed"`
	InputTokens  int64      `json:"input_tokens"`
	OutputTokens int64      `json:"output_tokens"`
	LastAt       *time.Time `json:"last_at"`
}

// Usage totals turns per agent since a time (zero for all time).
func (s *Store) Usage(ctx context.Context, since time.Time) ([]AgentUsage, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT agent_id, COUNT(*),
			SUM(status = 'failed'),
			COALESCE(SUM(json_extract(usage, '$.input_tokens')), 0),
			COALESCE(SUM(json_extract(usage, '$.output_tokens')), 0),
			MAX(created_at)
		FROM turns WHERE created_at >= ? GROUP BY agent_id`, formatTime(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentUsage{}
	for rows.Next() {
		var u AgentUsage
		var last string
		if err := rows.Scan(&u.AgentID, &u.Turns, &u.Failed, &u.InputTokens, &u.OutputTokens, &last); err != nil {
			return nil, err
		}
		t := parseTime(last)
		u.LastAt = &t
		out = append(out, u)
	}
	return out, rows.Err()
}

// SearchMessages finds complete messages containing q, newest first.
func (s *Store) SearchMessages(ctx context.Context, q string, limit int) ([]Message, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []Message{}, nil
	}
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	rows, err := s.DB.QueryContext(ctx, `SELECT `+messageColumns+` FROM messages
		WHERE body LIKE ? ESCAPE '\' AND status = 'complete' ORDER BY seq DESC LIMIT ?`, pattern, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
