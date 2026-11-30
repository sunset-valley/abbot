package workspace

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunset-valley/abbot/server/internal/files"
)

// fakeServer serves the daemon file API from a real files.Store.
func fakeServer(t *testing.T) (*httptest.Server, *files.Store) {
	store := files.New(t.TempDir())
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/daemon/rooms/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		list, _ := store.List(r.PathValue("id"))
		json.NewEncoder(w).Encode(list)
	})
	mux.HandleFunc("GET /api/daemon/rooms/{id}/files/content", func(w http.ResponseWriter, r *http.Request) {
		fh, _, err := store.Open(r.PathValue("id"), r.URL.Query().Get("path"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer fh.Close()
		io.Copy(w, fh)
	})
	mux.HandleFunc("PUT /api/daemon/rooms/{id}/files/content", func(w http.ResponseWriter, r *http.Request) {
		if _, err := store.Write(r.PathValue("id"), r.URL.Query().Get("path"), r.Body); err != nil {
			http.Error(w, err.Error(), 400)
		}
	})
	mux.HandleFunc("DELETE /api/daemon/rooms/{id}/files/content", func(w http.ResponseWriter, r *http.Request) {
		if err := store.Delete(r.PathValue("id"), r.URL.Query().Get("path")); err != nil {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, store
}

func read(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPullPush(t *testing.T) {
	srv, store := fakeServer(t)
	ctx := context.Background()
	room := "room_1"
	store.Write(room, "brief.md", strings.NewReader("from owner"))

	home := t.TempDir()
	ws := &Workspace{Client: &Client{ServerURL: srv.URL}, RoomID: room, Dir: filepath.Join(home, "w"), State: filepath.Join(home, "w.sync.json")}
	if err := ws.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(ws.Dir, "brief.md")); got != "from owner" {
		t.Fatalf("pulled %q", got)
	}

	// The agent edits one file, adds one, and leaves tool junk.
	os.WriteFile(filepath.Join(ws.Dir, "brief.md"), []byte("edited"), 0o644)
	os.MkdirAll(filepath.Join(ws.Dir, "out"), 0o755)
	os.WriteFile(filepath.Join(ws.Dir, "out", "summary.md"), []byte("new"), 0o644)
	os.MkdirAll(filepath.Join(ws.Dir, ".git"), 0o755)
	os.WriteFile(filepath.Join(ws.Dir, ".git", "HEAD"), []byte("x"), 0o644)
	changed, err := ws.Push(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(changed, ",") != "brief.md,out/summary.md" {
		t.Fatalf("changed %v", changed)
	}
	list, _ := store.List(room)
	if len(list) != 2 {
		t.Fatalf("server files %+v", list)
	}

	// Nothing changed: nothing uploaded.
	if changed, _ := ws.Push(ctx); len(changed) != 0 {
		t.Fatalf("second push changed %v", changed)
	}

	// The owner deletes a file on the server; the next pull removes it locally.
	store.Delete(room, "out/summary.md")
	if err := ws.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws.Dir, "out", "summary.md")); !os.IsNotExist(err) {
		t.Fatal("deleted file still present locally")
	}

	// The agent deletes a file locally; push deletes it on the server.
	os.Remove(filepath.Join(ws.Dir, "brief.md"))
	changed, err = ws.Push(ctx)
	if err != nil || strings.Join(changed, ",") != "brief.md" {
		t.Fatalf("delete push: %v %v", changed, err)
	}
	if list, _ := store.List(room); len(list) != 0 {
		t.Fatalf("server still has %+v", list)
	}
}

// TestKeepLocal: a second turn's pull must not overwrite (or delete) a file
// another turn changed and has not uploaded yet.
func TestKeepLocal(t *testing.T) {
	srv, store := fakeServer(t)
	ctx := context.Background()
	room := "room_1"
	store.Write(room, "index.md", strings.NewReader("v1"))
	store.Write(room, "old.md", strings.NewReader("old"))
	home := t.TempDir()
	ws := &Workspace{Client: &Client{ServerURL: srv.URL}, RoomID: room, Dir: filepath.Join(home, "m"), State: filepath.Join(home, "m.sync.json"), KeepLocal: true}
	if err := ws.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	// Turn A edits both files; meanwhile the server changes one and deletes
	// the other.
	os.WriteFile(filepath.Join(ws.Dir, "index.md"), []byte("from turn A"), 0o644)
	os.WriteFile(filepath.Join(ws.Dir, "old.md"), []byte("kept by A"), 0o644)
	store.Write(room, "index.md", strings.NewReader("v2"))
	store.Delete(room, "old.md")
	// Turn B starts and pulls.
	if err := ws.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(ws.Dir, "index.md")); got != "from turn A" {
		t.Fatalf("pull overwrote a local edit: %q", got)
	}
	if got := read(t, filepath.Join(ws.Dir, "old.md")); got != "kept by A" {
		t.Fatalf("pull removed a local edit: %q", got)
	}
	// Turn A's push uploads both: the later upload wins.
	changed, err := ws.Push(ctx)
	if err != nil || strings.Join(changed, ",") != "index.md,old.md" {
		t.Fatalf("push %v %v", changed, err)
	}
	// An unchanged local file is still updated from the server.
	store.Write(room, "index.md", strings.NewReader("v3"))
	if err := ws.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(ws.Dir, "index.md")); got != "v3" {
		t.Fatalf("unchanged file not updated: %q", got)
	}
}
