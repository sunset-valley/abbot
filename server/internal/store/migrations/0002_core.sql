-- Times are RFC 3339 UTC strings with nanoseconds.

CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);

CREATE TABLE rooms (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	archived INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE TABLE computers (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	-- JSON array of provider statuses last reported by botd.
	providers TEXT NOT NULL DEFAULT '[]',
	daemon_version TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	last_seen_at TEXT
);

CREATE TABLE pairing_codes (
	code TEXT PRIMARY KEY,
	expires_at TEXT NOT NULL
);

CREATE TABLE agents (
	id TEXT PRIMARY KEY,
	computer_id TEXT NOT NULL REFERENCES computers(id) ON DELETE CASCADE,
	-- Names are what @mentions match, so they are unique across all rooms.
	name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	avatar TEXT NOT NULL DEFAULT '',
	system_prompt TEXT NOT NULL DEFAULT '',
	provider TEXT NOT NULL,
	model TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE room_agents (
	room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
	agent_id TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
	PRIMARY KEY (room_id, agent_id)
);

CREATE TABLE messages (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	id TEXT NOT NULL UNIQUE,
	room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
	author_kind TEXT NOT NULL CHECK (author_kind IN ('owner', 'agent', 'system')),
	-- Agents may be deleted later; messages keep the name they were posted under.
	agent_id TEXT,
	author_name TEXT NOT NULL,
	body TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL CHECK (status IN ('complete', 'streaming', 'failed', 'cancelled')),
	error TEXT NOT NULL DEFAULT '',
	turn_id TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX messages_room_seq ON messages (room_id, seq);

-- What each agent has seen in each room and the provider session to resume.
CREATE TABLE agent_room_state (
	agent_id TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
	room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
	provider_session TEXT NOT NULL DEFAULT '',
	last_seen_seq INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (agent_id, room_id)
);

CREATE TABLE turns (
	id TEXT PRIMARY KEY,
	room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
	agent_id TEXT NOT NULL,
	message_id TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('running', 'complete', 'failed', 'cancelled')),
	usage TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	finished_at TEXT
);
