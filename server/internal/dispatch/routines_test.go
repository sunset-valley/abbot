package dispatch

import (
	"strings"
	"testing"
	"time"
)

func TestParseAt(t *testing.T) {
	loc, _ := time.LoadLocation("America/Edmonton")
	now := time.Date(2026, 11, 30, 21, 28, 16, 500, time.UTC)
	for in, want := range map[string]time.Time{
		"in 5m":                now.Add(5 * time.Minute).Truncate(time.Second),
		"In 2h 30m":            now.Add(150 * time.Minute).Truncate(time.Second),
		"2026-12-01 09:00":     time.Date(2026, 12, 1, 9, 0, 0, 0, loc),
		"2026-12-01T16:00:00Z": time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC),
	} {
		got, err := parseAt(in, loc, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("parseAt(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"in 5 minutes", "in -5m", "in 0s", "tomorrow"} {
		if _, err := parseAt(in, loc, now); err == nil {
			t.Errorf("parseAt(%q) should fail", in)
		}
	}
}

func TestNowNote(t *testing.T) {
	now := time.Date(2026, 11, 30, 21, 28, 0, 0, time.UTC)
	n := nowNote(now, "America/Edmonton")
	if !strings.Contains(n, "Monday 2026-11-30 15:28 America/Edmonton") || !strings.Contains(n, "routine_create") {
		t.Fatalf("note %q", n)
	}
	if !strings.Contains(nowNote(now, "Nowhere/Bogus"), "21:28 UTC") {
		t.Fatal("bad zone should fall back to UTC")
	}
}
