-- Where an owner message came from: web or slack. Slack messages are not
-- mirrored back to Slack.
ALTER TABLE messages ADD COLUMN source TEXT NOT NULL DEFAULT 'web';

-- A Slack channel (or DM) linked to a room with /bot link.
CREATE TABLE slack_links (
    channel_id TEXT PRIMARY KEY,
    room_id    TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL
);
CREATE INDEX slack_links_room ON slack_links(room_id);

-- The Slack copy of a room message, so streaming updates edit it in place.
CREATE TABLE slack_posts (
    message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL,
    ts         TEXT NOT NULL,
    PRIMARY KEY (message_id, channel_id)
);
