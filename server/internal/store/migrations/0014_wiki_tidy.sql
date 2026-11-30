-- Tidy-up jobs reorganize the wiki without reading a room, so wiki_jobs
-- gets a kind and room_id may be empty. No table references wiki_jobs, so
-- it is rebuilt in place.
CREATE TABLE wiki_jobs_new (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL DEFAULT 'ingest' CHECK (kind IN ('ingest', 'tidy')),
    room_id     TEXT REFERENCES rooms(id) ON DELETE CASCADE,
    agent_id    TEXT,
    from_seq    INTEGER NOT NULL DEFAULT 0,
    to_seq      INTEGER NOT NULL DEFAULT 0,
    status      TEXT NOT NULL,            -- running, complete, failed
    error       TEXT NOT NULL DEFAULT '',
    summary     TEXT NOT NULL DEFAULT '',
    changed     TEXT NOT NULL DEFAULT '[]',
    created_at  TEXT NOT NULL,
    finished_at TEXT
);
INSERT INTO wiki_jobs_new (id, kind, room_id, agent_id, from_seq, to_seq, status, error, summary, changed, created_at, finished_at)
    SELECT id, 'ingest', room_id, agent_id, from_seq, to_seq, status, error, summary, changed, created_at, finished_at FROM wiki_jobs;
DROP TABLE wiki_jobs;
ALTER TABLE wiki_jobs_new RENAME TO wiki_jobs;
CREATE INDEX wiki_jobs_created ON wiki_jobs(created_at);
CREATE INDEX wiki_jobs_room ON wiki_jobs(room_id, created_at);
