-- A room's task board. Tasks are numbered within their room (#3); deps is
-- a JSON array of the numbers of the tasks a task waits for.
CREATE TABLE tasks (
    id          TEXT PRIMARY KEY,
    room_id     TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    num         INTEGER NOT NULL,
    title       TEXT NOT NULL,
    detail      TEXT NOT NULL DEFAULT '',
    assignee_id TEXT REFERENCES agents(id) ON DELETE SET NULL,
    status      TEXT NOT NULL CHECK (status IN ('todo', 'doing', 'done', 'blocked', 'cancelled')),
    deps        TEXT NOT NULL DEFAULT '[]',
    result      TEXT NOT NULL DEFAULT '',
    error       TEXT NOT NULL DEFAULT '',
    created_by  TEXT NOT NULL,
    turn_id     TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    UNIQUE (room_id, num)
);

-- Turns a room started on its own (agent mentions, task wakes) since the
-- owner's last message there, and whether it is paused at the cap.
ALTER TABLE rooms ADD COLUMN auto_turns INTEGER NOT NULL DEFAULT 0;
ALTER TABLE rooms ADD COLUMN paused INTEGER NOT NULL DEFAULT 0;
