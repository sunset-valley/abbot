package ids

import (
	"strings"
	"testing"
	"time"
)

func TestNewIsSortableAndUnique(t *testing.T) {
	a := New("msg")
	time.Sleep(2 * time.Millisecond)
	b := New("msg")
	if !strings.HasPrefix(a, "msg_") || len(a) != len("msg_")+32 {
		t.Fatalf("bad id %q", a)
	}
	if a >= b {
		t.Fatalf("ids not time-sorted: %q >= %q", a, b)
	}
	seen := map[string]bool{}
	for range 1000 {
		id := New("x")
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestCodeAlphabet(t *testing.T) {
	c := Code(8)
	if len(c) != 8 || strings.ContainsAny(c, "01IO") {
		t.Fatalf("bad code %q", c)
	}
}
