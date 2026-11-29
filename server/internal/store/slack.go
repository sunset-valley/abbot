package store

import (
	"context"
	"time"
)

// SlackLink ties a Slack channel or DM to a room.
type SlackLink struct {
	ChannelID string    `json:"channel_id"`
	RoomID    string    `json:"room_id"`
	CreatedAt time.Time `json:"created_at"`
}

// SlackPost is the Slack copy of a room message.
type SlackPost struct {
	ChannelID string
	TS        string
}

// LinkSlack links a channel to a room, replacing any earlier link.
func (s *Store) LinkSlack(ctx context.Context, channelID, roomID string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO slack_links (channel_id, room_id, created_at) VALUES (?, ?, ?)
		ON CONFLICT(channel_id) DO UPDATE SET room_id = excluded.room_id, created_at = excluded.created_at`,
		channelID, roomID, formatTime(time.Now().UTC()))
	return err
}

// UnlinkSlack removes a channel's link.
func (s *Store) UnlinkSlack(ctx context.Context, channelID string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM slack_links WHERE channel_id = ?`, channelID)
	return affected(res, err)
}

// SlackRoom returns the room a channel is linked to.
func (s *Store) SlackRoom(ctx context.Context, channelID string) (string, error) {
	var room string
	err := s.DB.QueryRowContext(ctx, `SELECT room_id FROM slack_links WHERE channel_id = ?`, channelID).Scan(&room)
	return room, notFound(err)
}

// SlackLinks lists every link, or only a room's when roomID is set.
func (s *Store) SlackLinks(ctx context.Context, roomID string) ([]SlackLink, error) {
	q := `SELECT channel_id, room_id, created_at FROM slack_links`
	var args []any
	if roomID != "" {
		q += ` WHERE room_id = ?`
		args = append(args, roomID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SlackLink{}
	for rows.Next() {
		var l SlackLink
		var created string
		if err := rows.Scan(&l.ChannelID, &l.RoomID, &created); err != nil {
			return nil, err
		}
		l.CreatedAt = parseTime(created)
		out = append(out, l)
	}
	return out, rows.Err()
}

// SaveSlackPost records where a message was posted in Slack.
func (s *Store) SaveSlackPost(ctx context.Context, messageID, channelID, ts string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO slack_posts (message_id, channel_id, ts) VALUES (?, ?, ?)`, messageID, channelID, ts)
	return err
}

// SlackPosts returns a message's Slack copies.
func (s *Store) SlackPosts(ctx context.Context, messageID string) ([]SlackPost, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT channel_id, ts FROM slack_posts WHERE message_id = ?`, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SlackPost
	for rows.Next() {
		var p SlackPost
		if err := rows.Scan(&p.ChannelID, &p.TS); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
