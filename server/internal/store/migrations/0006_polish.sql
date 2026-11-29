-- Tool names a turn used, for the activity log.
ALTER TABLE turns ADD COLUMN tools TEXT NOT NULL DEFAULT '[]';
CREATE INDEX turns_created ON turns(created_at);

-- Token rotation: the new token is accepted alongside the old one until botd
-- confirms it saved it, then replaces it.
ALTER TABLE computers ADD COLUMN next_token_hash TEXT;
