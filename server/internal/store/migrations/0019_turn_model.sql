-- The model each turn ran on, as the agent named it when the turn started
-- (empty means the provider's default). Earlier turns take their agent's
-- current model, the best guess there is.
ALTER TABLE turns ADD COLUMN model TEXT NOT NULL DEFAULT '';
UPDATE turns SET model = COALESCE((SELECT model FROM agents WHERE agents.id = turns.agent_id), '');
