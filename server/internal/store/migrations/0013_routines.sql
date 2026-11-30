-- Routines wake one agent in one conversation on a schedule. A routine has
-- either a cron expression (with tz, an IANA zone) or a one-off time (at,
-- UTC). next_run_at is NULL while it is paused or after a one-off ran.
CREATE TABLE routines (
    id           TEXT PRIMARY KEY,
    room_id      TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    agent_id     TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    prompt       TEXT NOT NULL,
    cron         TEXT NOT NULL DEFAULT '',
    at           TEXT NOT NULL DEFAULT '',
    tz           TEXT NOT NULL DEFAULT 'UTC',
    state        TEXT NOT NULL DEFAULT '',
    browser      INTEGER NOT NULL DEFAULT 0,
    remember     INTEGER NOT NULL DEFAULT 0,
    missed       TEXT NOT NULL DEFAULT 'skip' CHECK (missed IN ('skip', 'once')),
    enabled      INTEGER NOT NULL DEFAULT 1,
    next_run_at  TEXT,
    failures     INTEGER NOT NULL DEFAULT 0,
    -- A run missed while the computer was offline, waiting to run once on
    -- reconnect; and whether the owner was told about missing runs.
    missed_at    TEXT,
    missed_noted INTEGER NOT NULL DEFAULT 0,
    created_by   TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE INDEX routines_due ON routines (enabled, next_run_at);
CREATE INDEX routines_room ON routines (room_id, agent_id);

CREATE TABLE routine_runs (
    id           TEXT PRIMARY KEY,
    routine_id   TEXT NOT NULL REFERENCES routines(id) ON DELETE CASCADE,
    scheduled_at TEXT NOT NULL,
    started_at   TEXT NOT NULL,
    status       TEXT NOT NULL CHECK (status IN ('running', 'ok', 'quiet', 'failed', 'skipped', 'missed', 'capped')),
    turn_id      TEXT,
    error        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX routine_runs_routine ON routine_runs (routine_id, started_at);
CREATE INDEX routine_runs_started ON routine_runs (started_at);

-- A routine run's trigger and reply; quiet ones ("nothing new") fold into
-- one line and stay out of agents' history.
ALTER TABLE messages ADD COLUMN routine_id TEXT;
ALTER TABLE messages ADD COLUMN quiet INTEGER NOT NULL DEFAULT 0;
