-- Direct messages: a room of kind 'dm' holds the owner's one-to-one
-- conversation with one agent, and goes when the agent goes.
ALTER TABLE rooms ADD COLUMN kind TEXT NOT NULL DEFAULT 'room' CHECK (kind IN ('room', 'dm'));
ALTER TABLE rooms ADD COLUMN agent_id TEXT REFERENCES agents(id) ON DELETE CASCADE;
CREATE UNIQUE INDEX rooms_dm_agent ON rooms(agent_id) WHERE kind = 'dm';
