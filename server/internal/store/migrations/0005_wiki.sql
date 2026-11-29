-- The wiki: every revision of every page. The current page is the newest
-- revision of its path; a deleted page has a newest revision with deleted = 1.
CREATE TABLE wiki_revisions (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    path       TEXT NOT NULL,
    body       TEXT NOT NULL,
    deleted    INTEGER NOT NULL DEFAULT 0,
    author     TEXT NOT NULL,             -- librarian or owner
    note       TEXT NOT NULL DEFAULT '',
    sources    TEXT NOT NULL DEFAULT '[]', -- JSON [{room_id, from_seq, to_seq}]
    job_id     TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX wiki_revisions_path ON wiki_revisions(path, id);

-- How far into each room the librarian has read.
CREATE TABLE wiki_checkpoints (
    room_id    TEXT PRIMARY KEY REFERENCES rooms(id) ON DELETE CASCADE,
    last_seq   INTEGER NOT NULL,
    updated_at TEXT NOT NULL
);

-- Ingest jobs: one room's messages from_seq..to_seq, run by the librarian.
CREATE TABLE wiki_jobs (
    id          TEXT PRIMARY KEY,
    room_id     TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    agent_id    TEXT,
    from_seq    INTEGER NOT NULL,
    to_seq      INTEGER NOT NULL,
    status      TEXT NOT NULL,            -- running, complete, failed
    error       TEXT NOT NULL DEFAULT '',
    summary     TEXT NOT NULL DEFAULT '',
    changed     TEXT NOT NULL DEFAULT '[]',
    created_at  TEXT NOT NULL,
    finished_at TEXT
);
CREATE INDEX wiki_jobs_created ON wiki_jobs(created_at);

-- Owner control over what is remembered.
ALTER TABLE rooms ADD COLUMN memory INTEGER NOT NULL DEFAULT 1;
ALTER TABLE messages ADD COLUMN memory INTEGER NOT NULL DEFAULT 1;
