-- The owner's to-dos: things an agent noticed only the owner can do (reply
-- to someone, pay a bill). Open until the owner ticks or dismisses one, or
-- an agent sees it resolved and closes it with a note. The room, agent and
-- message are where it was added; it outlives a deleted agent or message.
CREATE TABLE todos (
    id         TEXT PRIMARY KEY,
    title      TEXT NOT NULL,
    detail     TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL CHECK (status IN ('open', 'done', 'dismissed')),
    note       TEXT NOT NULL DEFAULT '',
    closed_by  TEXT NOT NULL DEFAULT '',
    room_id    TEXT REFERENCES rooms(id) ON DELETE SET NULL,
    agent_id   TEXT REFERENCES agents(id) ON DELETE SET NULL,
    message_id TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    closed_at  TEXT
);

CREATE INDEX todos_status ON todos (status, created_at);
