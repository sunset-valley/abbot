package daemon

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// TestRemoveRoom: a deleted room's local folder goes once the turn running
// there has stopped; other rooms are untouched.
func TestRemoveRoom(t *testing.T) {
	home := t.TempDir()
	room := "room_" + "0123456789abcdef0123456789abcdef"
	other := "room_" + "fedcba9876543210fedcba9876543210"
	for _, p := range []string{
		filepath.Join(home, "rooms", room, "agent_x", "a.md"),
		filepath.Join(home, "rooms", room, "memory", "brief.md"),
		filepath.Join(home, "rooms", other, "agent_x", "b.md"),
	} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	run := &runningTurn{roomID: room, done: make(chan struct{})}
	stopped := false
	run.stop = func() {
		if !stopped {
			stopped = true
			close(run.done)
		}
	}
	d := &Daemon{Home: home, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		running: map[string]*runningTurn{"turn_1": run}}

	d.removeRoom(room)
	if !stopped {
		t.Fatal("the room's turn was not stopped")
	}
	if _, err := os.Stat(filepath.Join(home, "rooms", room)); !os.IsNotExist(err) {
		t.Fatalf("room folder still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "rooms", other, "agent_x", "b.md")); err != nil {
		t.Fatalf("other room touched: %v", err)
	}
	d.removeRoom("../escape") // refused, no panic
}
