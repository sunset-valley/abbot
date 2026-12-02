-- Mail discussions: the mail app's conversation with one agent about one
-- email thread. It is a DM (kind 'dm') with the mail columns set, so it
-- behaves like one (every message gets a reply, no task board) but is not
-- the agent's DM and is listed only in the mail app.
ALTER TABLE rooms ADD COLUMN mail_connection_id TEXT REFERENCES connections(id) ON DELETE CASCADE;
ALTER TABLE rooms ADD COLUMN mail_thread_id TEXT NOT NULL DEFAULT '';
ALTER TABLE rooms ADD COLUMN mail_message_id TEXT NOT NULL DEFAULT '';

DROP INDEX rooms_dm_agent;
CREATE UNIQUE INDEX rooms_dm_agent ON rooms(agent_id) WHERE kind = 'dm' AND mail_thread_id = '';
CREATE UNIQUE INDEX rooms_mail_thread ON rooms(agent_id, mail_connection_id, mail_thread_id) WHERE mail_thread_id != '';
