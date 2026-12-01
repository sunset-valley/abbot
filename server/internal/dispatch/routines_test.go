package dispatch

import (
	"strings"
	"testing"
	"time"

	"github.com/sunset-valley/abbot/server/internal/protocol"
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

func TestIsNothingNew(t *testing.T) {
	for text, want := range map[string]bool{
		"NOTHING_NEW":    true,
		"`NOTHING_NEW`.": true,
		"我发现了两笔新的交易，现在需要去重。\n\nNOTHING_NEW":      true,
		"Checked the inbox.\nNOTHING_NEW\n":      true,
		"Two new mails from Ann.":                false,
		"NOTHING_NEW\n\nActually, one new mail.": false,
		"":                                       false,
	} {
		if got := isNothingNew(text); got != want {
			t.Errorf("isNothingNew(%q) = %v", text, got)
		}
	}
}

func TestQuietRun(t *testing.T) {
	for _, c := range []struct {
		text         string
		files, cards int
		want         bool
	}{
		{"NOTHING_NEW", 0, 0, true},
		{"Checked.\nNOTHING_NEW", 0, 0, true},
		{"", 0, 0, true},
		{"", 1, 0, false},
		{"", 0, 1, false},
		{"Two new mails.", 0, 0, false},
	} {
		if got := quietRun(c.text, c.files, c.cards); got != c.want {
			t.Errorf("quietRun(%q, %d, %d) = %v", c.text, c.files, c.cards, got)
		}
	}
}

func TestRoutineReply(t *testing.T) {
	if got := routineReply(protocol.TurnDone{Text: "Opening.\n\nTwo new.", Final: "Two new."}); got != "Two new." {
		t.Errorf("final: %q", got)
	}
	if got := routineReply(protocol.TurnDone{Text: " Two new. "}); got != "Two new." {
		t.Errorf("old botd: %q", got)
	}
}
