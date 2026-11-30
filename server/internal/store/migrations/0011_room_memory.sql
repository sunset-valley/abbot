-- Room memory: the owner's brief, and notes the owner and member agents
-- keep for the whole room.
ALTER TABLE rooms ADD COLUMN brief TEXT NOT NULL DEFAULT '';

CREATE TABLE room_notes (
    id          TEXT PRIMARY KEY,
    room_id     TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    author_kind TEXT NOT NULL CHECK (author_kind IN ('owner', 'agent')),
    agent_id    TEXT,
    author_name TEXT NOT NULL,
    body        TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX room_notes_room ON room_notes(room_id, created_at);
