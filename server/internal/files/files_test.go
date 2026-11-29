package files

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanPath(t *testing.T) {
	ok := map[string]string{"a.md": "a.md", "docs/./b.md": "docs/b.md", "docs\\c.md": "docs/c.md", "x/../y.txt": "y.txt"}
	for in, want := range ok {
		if got, err := CleanPath(in); err != nil || got != want {
			t.Errorf("CleanPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "/etc/passwd", "../x", "a/../../x", ".git/config", "docs/.env", "."} {
		if _, err := CleanPath(bad); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("CleanPath(%q) accepted", bad)
		}
	}
}

func TestWriteListRevisionsDelete(t *testing.T) {
	data := t.TempDir()
	s := New(data)
	room := "room_1"

	f, err := s.Write(room, "notes/plan.md", strings.NewReader("v1"))
	if err != nil || f.Size != 2 || f.Path != "notes/plan.md" {
		t.Fatalf("write v1: %+v %v", f, err)
	}
	// Same content: no revision.
	s.Write(room, "notes/plan.md", strings.NewReader("v1"))
	// New content: the old version becomes a revision.
	f2, _ := s.Write(room, "notes/plan.md", strings.NewReader("v2"))
	if f2.SHA256 == f.SHA256 {
		t.Fatal("hash did not change")
	}
	revs, _ := os.ReadDir(filepath.Join(data, "rooms", room, "revisions", "notes", "plan.md"))
	if len(revs) != 1 {
		t.Fatalf("want 1 revision, got %d", len(revs))
	}

	list, err := s.List(room)
	if err != nil || len(list) != 1 || list[0].SHA256 != f2.SHA256 {
		t.Fatalf("list: %+v %v", list, err)
	}
	fh, _, err := s.Open(room, "notes/plan.md")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(fh)
	fh.Close()
	if string(b) != "v2" {
		t.Fatalf("content %q", b)
	}

	if err := s.Delete(room, "notes/plan.md"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(room); len(list) != 0 {
		t.Fatalf("after delete: %+v", list)
	}
	if _, err := os.Stat(filepath.Join(data, "rooms", room, "files", "notes")); !os.IsNotExist(err) {
		t.Fatal("empty directory left behind")
	}
	if _, _, err := s.Open(room, "notes/plan.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("open deleted: %v", err)
	}
	if list, err := s.List("room_empty"); err != nil || len(list) != 0 {
		t.Fatalf("empty room: %v %v", list, err)
	}
}
