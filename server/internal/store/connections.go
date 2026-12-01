package store

import (
	"context"
	"time"

	"github.com/sunset-valley/abbot/server/internal/ids"
)

// Connection kinds.
const (
	ConnGmail    = "gmail"
	ConnCalendar = "gcal" // Google Calendar
	// ConnEzbk is an ezBookkeeping server, reached through its MCP endpoint:
	// Account holds the endpoint's URL and AccessToken the owner's token.
	ConnEzbk = "ezbk"
)

// Connection statuses.
const (
	ConnOK        = "ok"
	ConnReconnect = "reconnect" // the service refused the refresh token
)

// Connection access levels an agent is granted.
const (
	AccessRead  = "read"
	AccessWrite = "write"
)

// Connection is one of the owner's accounts on an outside service. The
// tokens stay on the server and are never sent to clients.
type Connection struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Account      string    `json:"account"` // the Google account's email address, or an ezBookkeeping MCP URL
	RefreshToken string    `json:"-"`
	AccessToken  string    `json:"-"`
	ExpiresAt    time.Time `json:"-"`
	Scope        string    `json:"scope"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	// Agents granted this connection, filled by Connections.
	Agents []ConnectionGrant `json:"agents"`
}

// ConnectionGrant lets one agent use a connection.
type ConnectionGrant struct {
	AgentID string `json:"agent_id"`
	Access  string `json:"access"` // AccessRead or AccessWrite
}

const connColumns = `id, kind, account, refresh_token, access_token, expires_at, scope, status, created_at, updated_at`

func scanConnection(scan func(...any) error) (Connection, error) {
	var c Connection
	var expires, created, updated string
	if err := scan(&c.ID, &c.Kind, &c.Account, &c.RefreshToken, &c.AccessToken, &expires, &c.Scope, &c.Status, &created, &updated); err != nil {
		return Connection{}, notFound(err)
	}
	c.ExpiresAt, c.CreatedAt, c.UpdatedAt = parseTime(expires), parseTime(created), parseTime(updated)
	return c, nil
}

func optFormat(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return formatTime(t)
}

// SaveConnection adds a connection, or replaces the tokens of the one with
// the same kind and account (a reconnect), keeping its ID and grants.
func (s *Store) SaveConnection(ctx context.Context, c Connection) (Connection, error) {
	ts := now()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO connections (`+connColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, 'ok', ?, ?)
		ON CONFLICT (kind, account) DO UPDATE SET refresh_token = excluded.refresh_token, access_token = excluded.access_token,
		expires_at = excluded.expires_at, scope = excluded.scope, status = 'ok', updated_at = excluded.updated_at`,
		ids.New("conn"), c.Kind, c.Account, c.RefreshToken, c.AccessToken, optFormat(c.ExpiresAt), c.Scope, ts, ts)
	if err != nil {
		return Connection{}, err
	}
	return scanConnection(s.DB.QueryRowContext(ctx, `SELECT `+connColumns+` FROM connections WHERE kind = ? AND account = ?`, c.Kind, c.Account).Scan)
}

// GetConnection returns one connection, without its grants.
func (s *Store) GetConnection(ctx context.Context, id string) (Connection, error) {
	return scanConnection(s.DB.QueryRowContext(ctx, `SELECT `+connColumns+` FROM connections WHERE id = ?`, id).Scan)
}

// Connections lists every connection with its grants, oldest first.
func (s *Store) Connections(ctx context.Context) ([]Connection, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+connColumns+` FROM connections ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	out := []Connection{}
	for rows.Next() {
		c, err := scanConnection(rows.Scan)
		if err != nil {
			rows.Close()
			return nil, err
		}
		c.Agents = []ConnectionGrant{}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	grants, err := s.DB.QueryContext(ctx, `SELECT connection_id, agent_id, access FROM connection_agents ORDER BY agent_id`)
	if err != nil {
		return nil, err
	}
	defer grants.Close()
	byID := map[string]int{}
	for i, c := range out {
		byID[c.ID] = i
	}
	for grants.Next() {
		var connID string
		var g ConnectionGrant
		if err := grants.Scan(&connID, &g.AgentID, &g.Access); err != nil {
			return nil, err
		}
		if i, ok := byID[connID]; ok {
			out[i].Agents = append(out[i].Agents, g)
		}
	}
	return out, grants.Err()
}

// AgentConnection is a connection an agent may use, with its access.
type AgentConnection struct {
	Connection
	Access string
}

// AgentConnections lists the connections granted to an agent.
func (s *Store) AgentConnections(ctx context.Context, agentID string) ([]AgentConnection, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT c.id, c.kind, c.account, c.refresh_token, c.access_token, c.expires_at, c.scope, c.status,
		c.created_at, c.updated_at, g.access FROM connections c JOIN connection_agents g ON g.connection_id = c.id
		WHERE g.agent_id = ? ORDER BY c.created_at, c.id`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentConnection
	for rows.Next() {
		var ac AgentConnection
		c, err := scanConnection(func(dest ...any) error { return rows.Scan(append(dest, &ac.Access)...) })
		if err != nil {
			return nil, err
		}
		ac.Connection = c
		out = append(out, ac)
	}
	return out, rows.Err()
}

// SetConnectionAgents replaces a connection's grants.
func (s *Store) SetConnectionAgents(ctx context.Context, id string, grants []ConnectionGrant) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := affected(tx.ExecContext(ctx, `UPDATE connections SET updated_at = ? WHERE id = ?`, now(), id)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM connection_agents WHERE connection_id = ?`, id); err != nil {
		return err
	}
	for _, g := range grants {
		if _, err := tx.ExecContext(ctx, `INSERT INTO connection_agents (connection_id, agent_id, access) VALUES (?, ?, ?)`, id, g.AgentID, g.Access); err != nil {
			return notFound(err)
		}
	}
	return tx.Commit()
}

// UpdateConnectionToken saves a refreshed access token.
func (s *Store) UpdateConnectionToken(ctx context.Context, id, accessToken string, expires time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE connections SET access_token = ?, expires_at = ?, updated_at = ? WHERE id = ?`,
		accessToken, optFormat(expires), now(), id)
	return err
}

// SetConnectionStatus marks a connection ok or in need of a reconnect.
func (s *Store) SetConnectionStatus(ctx context.Context, id, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE connections SET status = ?, access_token = '', updated_at = ? WHERE id = ?`, status, now(), id)
	return err
}

// AccountShared reports whether another connection than id uses the same
// account, such as Gmail and Calendar for one Google address.
func (s *Store) AccountShared(ctx context.Context, id, account string) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM connections WHERE id != ? AND account = ? COLLATE NOCASE`, id, account).Scan(&n)
	return n > 0, err
}

// DeleteConnection removes a connection and its grants.
func (s *Store) DeleteConnection(ctx context.Context, id string) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM connections WHERE id = ?`, id))
}
