-- When a session's context fills up, the agent writes a summary of it
-- before the session is dropped; its next session starts from that summary
-- and the most recent messages.
ALTER TABLE agent_room_state ADD COLUMN summary TEXT NOT NULL DEFAULT '';
