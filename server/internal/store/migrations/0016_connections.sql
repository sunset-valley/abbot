-- Connections are the owner's accounts on outside services (first Gmail)
-- that the server uses on agents' behalf. The OAuth tokens never leave the
-- server. status is 'ok', or 'reconnect' once the service refused the
-- refresh token.
CREATE TABLE connections (
    id            TEXT PRIMARY KEY,
    kind          TEXT NOT NULL,
    account       TEXT NOT NULL,
    refresh_token TEXT NOT NULL,
    access_token  TEXT NOT NULL DEFAULT '',
    expires_at    TEXT NOT NULL DEFAULT '',
    scope         TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'ok',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    UNIQUE (kind, account)
);

-- Which agents may use a connection, and how: 'read' or 'write' (read,
-- send, drafts and labels).
CREATE TABLE connection_agents (
    connection_id TEXT NOT NULL REFERENCES connections(id) ON DELETE CASCADE,
    agent_id      TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    access        TEXT NOT NULL DEFAULT 'write' CHECK (access IN ('read', 'write')),
    PRIMARY KEY (connection_id, agent_id)
);

-- A routine run gets the connection tools only when its routine asks.
ALTER TABLE routines ADD COLUMN connections INTEGER NOT NULL DEFAULT 0;
