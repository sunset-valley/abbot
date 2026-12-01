-- The mail cache: Gmail messages Bot has fetched, received in the last 700
-- days, with what agents worked out about them. Headers, snippet and body
-- never change once fetched; labels are kept fresh from Gmail's history.
CREATE TABLE gmail_messages (
    connection_id TEXT NOT NULL REFERENCES connections(id) ON DELETE CASCADE,
    id            TEXT NOT NULL,
    thread_id     TEXT NOT NULL DEFAULT '',
    received_at   TEXT NOT NULL,
    sender        TEXT NOT NULL DEFAULT '',
    recipients    TEXT NOT NULL DEFAULT '',
    cc            TEXT NOT NULL DEFAULT '',
    subject       TEXT NOT NULL DEFAULT '',
    snippet       TEXT NOT NULL DEFAULT '',
    labels        TEXT NOT NULL DEFAULT '[]',
    -- The body, once an agent or the owner opened the message in full: the
    -- text/plain part and the sanitized HTML part.
    has_body      INTEGER NOT NULL DEFAULT 0,
    body_text     TEXT NOT NULL DEFAULT '',
    body_html     TEXT NOT NULL DEFAULT '',
    attachments   TEXT NOT NULL DEFAULT '[]',
    -- An agent's judgement: important is NULL until one judged it.
    important     INTEGER,
    summary       TEXT NOT NULL DEFAULT '',
    judged_by     TEXT NOT NULL DEFAULT '',
    judged_at     TEXT NOT NULL DEFAULT '',
    fetched_at    TEXT NOT NULL,
    PRIMARY KEY (connection_id, id)
);
CREATE INDEX gmail_messages_received ON gmail_messages (received_at);

-- Where label syncing left off for each connection.
ALTER TABLE connections ADD COLUMN history_id TEXT NOT NULL DEFAULT '';
ALTER TABLE connections ADD COLUMN synced_at TEXT NOT NULL DEFAULT '';

-- Mail cards an agent attached to a message, as a JSON array.
ALTER TABLE messages ADD COLUMN cards TEXT NOT NULL DEFAULT '[]';
