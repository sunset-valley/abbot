-- Apps are small built-in services agents use through tools, turned on one
-- by one. app_agents says which agents may use which app.
CREATE TABLE app_agents (
    app      TEXT NOT NULL,
    agent_id TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    PRIMARY KEY (app, agent_id)
);

-- The RSS app: feeds agents publish entries to, served as RSS at a private
-- URL that carries the app's token (meta key rss_token).
CREATE TABLE rss_feeds (
    id          TEXT PRIMARY KEY,
    slug        TEXT NOT NULL UNIQUE,
    title       TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

-- One entry per source_id in a feed: publishing the same source_id again
-- replaces the entry and raises its revision, keeping its guid.
CREATE TABLE rss_entries (
    id           TEXT PRIMARY KEY,
    feed_id      TEXT NOT NULL REFERENCES rss_feeds(id) ON DELETE CASCADE,
    source_id    TEXT NOT NULL,
    guid         TEXT NOT NULL,
    title        TEXT NOT NULL,
    url          TEXT NOT NULL DEFAULT '',
    summary      TEXT NOT NULL,
    published_at TEXT NOT NULL,
    revision     INTEGER NOT NULL DEFAULT 1,
    agent_id     TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    UNIQUE (feed_id, source_id)
);
CREATE INDEX rss_entries_feed_published ON rss_entries (feed_id, published_at DESC);
