package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/ids"
)

// AppRSS is the RSS app's ID.
const AppRSS = "rss"

// AppAgents lists the agents allowed to use an app.
func (s *Store) AppAgents(ctx context.Context, app string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT agent_id FROM app_agents WHERE app = ? ORDER BY agent_id`, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// AgentHasApp reports whether an agent may use an app.
func (s *Store) AgentHasApp(ctx context.Context, app, agentID string) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_agents WHERE app = ? AND agent_id = ?`, app, agentID).Scan(&n)
	return n > 0, err
}

// SetAppAgents replaces the agents allowed to use an app. An unknown agent
// is ErrNotFound.
func (s *Store) SetAppAgents(ctx context.Context, app string, agentIDs []string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_agents WHERE app = ?`, app); err != nil {
		return err
	}
	for _, id := range agentIDs {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_agents (app, agent_id) VALUES (?, ?)`, app, id); err != nil {
			if isForeignKey(err) {
				return ErrNotFound
			}
			return err
		}
	}
	return tx.Commit()
}

// RSSFeed is one feed of the RSS app.
type RSSFeed struct {
	ID              string     `json:"id"`
	Slug            string     `json:"slug"`
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	Entries         int        `json:"entries"`
	LastPublishedAt *time.Time `json:"last_published_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

const feedSelect = `SELECT f.id, f.slug, f.title, f.description, f.created_at, f.updated_at,
	(SELECT COUNT(*) FROM rss_entries e WHERE e.feed_id = f.id),
	(SELECT MAX(e.published_at) FROM rss_entries e WHERE e.feed_id = f.id)
	FROM rss_feeds f`

func scanFeed(scan func(...any) error) (RSSFeed, error) {
	var f RSSFeed
	var created, updated string
	var last sql.NullString
	if err := scan(&f.ID, &f.Slug, &f.Title, &f.Description, &created, &updated, &f.Entries, &last); err != nil {
		return RSSFeed{}, notFound(err)
	}
	f.CreatedAt, f.UpdatedAt = parseTime(created), parseTime(updated)
	if last.Valid && last.String != "" {
		t := parseTime(last.String)
		f.LastPublishedAt = &t
	}
	return f, nil
}

// RSSFeeds lists every feed by slug.
func (s *Store) RSSFeeds(ctx context.Context) ([]RSSFeed, error) {
	rows, err := s.DB.QueryContext(ctx, feedSelect+` ORDER BY f.slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RSSFeed{}
	for rows.Next() {
		f, err := scanFeed(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetRSSFeed returns a feed by ID.
func (s *Store) GetRSSFeed(ctx context.Context, id string) (RSSFeed, error) {
	return scanFeed(s.DB.QueryRowContext(ctx, feedSelect+` WHERE f.id = ?`, id).Scan)
}

// RSSFeedBySlug returns a feed by slug.
func (s *Store) RSSFeedBySlug(ctx context.Context, slug string) (RSSFeed, error) {
	return scanFeed(s.DB.QueryRowContext(ctx, feedSelect+` WHERE f.slug = ?`, slug).Scan)
}

// CreateRSSFeed adds a feed; a taken slug is ErrConflict.
func (s *Store) CreateRSSFeed(ctx context.Context, slug, title, description string) (RSSFeed, error) {
	id, ts := ids.New("feed"), now()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO rss_feeds (id, slug, title, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, slug, title, description, ts, ts)
	if err != nil {
		return RSSFeed{}, conflict(err)
	}
	return s.GetRSSFeed(ctx, id)
}

// UpdateRSSFeed changes a feed's title and description.
func (s *Store) UpdateRSSFeed(ctx context.Context, id, title, description string) (RSSFeed, error) {
	if err := affected(s.DB.ExecContext(ctx, `UPDATE rss_feeds SET title = ?, description = ?, updated_at = ? WHERE id = ?`,
		title, description, now(), id)); err != nil {
		return RSSFeed{}, err
	}
	return s.GetRSSFeed(ctx, id)
}

// DeleteRSSFeed removes a feed and its entries.
func (s *Store) DeleteRSSFeed(ctx context.Context, id string) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM rss_feeds WHERE id = ?`, id))
}

// RSSEntry is one published item of a feed. Summary is markdown.
type RSSEntry struct {
	ID          string    `json:"id"`
	FeedID      string    `json:"feed_id"`
	SourceID    string    `json:"source_id"`
	GUID        string    `json:"guid"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	Summary     string    `json:"summary"`
	PublishedAt time.Time `json:"published_at"`
	Revision    int       `json:"revision"`
	AgentID     string    `json:"agent_id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

const entryColumns = `id, feed_id, source_id, guid, title, url, summary, published_at, revision, agent_id, created_at, updated_at`

func scanEntry(scan func(...any) error) (RSSEntry, error) {
	var e RSSEntry
	var published, created, updated string
	if err := scan(&e.ID, &e.FeedID, &e.SourceID, &e.GUID, &e.Title, &e.URL, &e.Summary, &published, &e.Revision, &e.AgentID, &created, &updated); err != nil {
		return RSSEntry{}, notFound(err)
	}
	e.PublishedAt, e.CreatedAt, e.UpdatedAt = parseTime(published), parseTime(created), parseTime(updated)
	return e, nil
}

// RSSEntries lists a feed's newest entries first, at most limit.
func (s *Store) RSSEntries(ctx context.Context, feedID string, limit int) ([]RSSEntry, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+entryColumns+` FROM rss_entries WHERE feed_id = ? ORDER BY published_at DESC, id DESC LIMIT ?`, feedID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RSSEntry{}
	for rows.Next() {
		e, err := scanEntry(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RSSEntryBySource returns a feed's entry for a source ID.
func (s *Store) RSSEntryBySource(ctx context.Context, feedID, sourceID string) (RSSEntry, error) {
	return scanEntry(s.DB.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM rss_entries WHERE feed_id = ? AND source_id = ?`, feedID, sourceID).Scan)
}

// GetRSSEntry returns an entry by ID.
func (s *Store) GetRSSEntry(ctx context.Context, id string) (RSSEntry, error) {
	return scanEntry(s.DB.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM rss_entries WHERE id = ?`, id).Scan)
}

// Publish results.
const (
	PublishCreated   = "published"
	PublishUpdated   = "updated"
	PublishUnchanged = "unchanged"
)

// PublishRSSEntry adds the entry, or replaces the feed's entry with the same
// source ID, raising its revision and keeping its ID and guid. Publishing the
// same content again changes nothing.
func (s *Store) PublishRSSEntry(ctx context.Context, e RSSEntry) (RSSEntry, string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return RSSEntry{}, "", err
	}
	defer tx.Rollback()
	old, err := scanEntry(tx.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM rss_entries WHERE feed_id = ? AND source_id = ?`, e.FeedID, e.SourceID).Scan)
	ts := now()
	var status string
	switch {
	case err == ErrNotFound:
		e.ID = ids.New("rss")
		e.GUID = e.ID
		e.Revision = 1
		status = PublishCreated
		_, err = tx.ExecContext(ctx, `INSERT INTO rss_entries (`+entryColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.ID, e.FeedID, e.SourceID, e.GUID, e.Title, e.URL, e.Summary, formatTime(e.PublishedAt), e.Revision, e.AgentID, ts, ts)
	case err != nil:
		return RSSEntry{}, "", err
	case old.Title == e.Title && old.URL == e.URL && old.Summary == e.Summary && old.PublishedAt.Equal(e.PublishedAt):
		return old, PublishUnchanged, nil
	default:
		e.ID, e.GUID, e.Revision = old.ID, old.GUID, old.Revision+1
		status = PublishUpdated
		_, err = tx.ExecContext(ctx, `UPDATE rss_entries SET title = ?, url = ?, summary = ?, published_at = ?, revision = ?, agent_id = ?, updated_at = ? WHERE id = ?`,
			e.Title, e.URL, e.Summary, formatTime(e.PublishedAt), e.Revision, e.AgentID, ts, e.ID)
	}
	if err != nil {
		return RSSEntry{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return RSSEntry{}, "", err
	}
	got, err := s.GetRSSEntry(ctx, e.ID)
	return got, status, err
}

// DeleteRSSEntry removes an entry.
func (s *Store) DeleteRSSEntry(ctx context.Context, id string) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM rss_entries WHERE id = ?`, id))
}

func isForeignKey(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}
