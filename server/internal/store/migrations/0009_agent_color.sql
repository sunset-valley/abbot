-- Each agent has an identity color (#rrggbb) the app draws it in; empty
-- means the app picks one from the agent's id.
ALTER TABLE agents ADD COLUMN color TEXT NOT NULL DEFAULT '';
