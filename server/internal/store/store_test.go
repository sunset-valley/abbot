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
