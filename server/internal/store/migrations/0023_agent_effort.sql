-- An agent's reasoning effort (low, medium, high, max); empty leaves the
-- provider's default.
ALTER TABLE agents ADD COLUMN effort TEXT NOT NULL DEFAULT '';
