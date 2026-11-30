package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenMigratesAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "bot.db")

	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES ('k', 'v')`); err != nil {
		t.Fatalf("meta table missing: %v", err)
	}
	s.Close()

	// Reopening must not re-run migrations or lose data.
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var value string
	if err := s.DB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'k'`).Scan(&value); err != nil || value != "v" {
		t.Fatalf("got %q, %v", value, err)
	}
	var count int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	migrations, _ := listMigrations()
	if count != len(migrations) {
		t.Fatalf("schema_migrations has %d rows, want %d", count, len(migrations))
	}
}

func TestMigrationResetsProviderSessions(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bot.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	// A session saved before migration 15 ran.
	for _, q := range []string{
		`PRAGMA foreign_keys = OFF`,
		`INSERT INTO agent_room_state (agent_id, room_id, provider_session, last_seen_seq) VALUES ('a', 'r', 'ses_old', 7)`,
		`DELETE FROM schema_migrations WHERE version = 15`,
	} {
		if _, err := s.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()

	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var session string
	var seen int
	if err := s.DB.QueryRowContext(ctx, `SELECT provider_session, last_seen_seq FROM agent_room_state WHERE agent_id = 'a'`).Scan(&session, &seen); err != nil {
		t.Fatal(err)
	}
	if session != "" || seen != 7 {
		t.Fatalf("got session %q, last seen %d; want the session cleared and 7 kept", session, seen)
	}
}

func TestBackup(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.CreateRoom(ctx, "kept"); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "copy.db")
	if err := s.Backup(ctx, dest); err != nil {
		t.Fatal(err)
	}
	c, err := Open(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rooms, err := c.ListRooms(ctx)
	if err != nil || len(rooms) != 1 || rooms[0].Name != "kept" {
		t.Fatalf("backup rooms: %+v %v", rooms, err)
	}
}

func TestQuietMessagesSkipPreview(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	room, err := s.CreateRoom(ctx, "dm")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertMessage(ctx, Message{RoomID: room.ID, AuthorKind: "owner", AuthorName: "owner", Body: "hello", Status: "complete"}); err != nil {
		t.Fatal(err)
	}
	quiet, err := s.InsertMessage(ctx, Message{RoomID: room.ID, AuthorKind: "system", AuthorName: "Check", Body: "Check the page.", Status: "complete"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMessageQuiet(ctx, quiet.ID); err != nil {
		t.Fatal(err)
	}
	rooms, err := s.ListRooms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) != 1 || rooms[0].LastMessage == nil || rooms[0].LastMessage.Body != "hello" {
		t.Fatalf("preview: %+v", rooms[0].LastMessage)
	}
}
