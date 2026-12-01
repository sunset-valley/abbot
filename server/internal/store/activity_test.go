package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestSummary(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.DB.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct{ id, model, status, usage, at string }{
		// 23:30 UTC on the 1st is the 2nd at UTC+8.
		{"t1", "openai/gpt-5", "complete", `{"input_tokens":100,"output_tokens":10,"cache_read_tokens":50,"cost":0.25}`, "2026-11-01T23:30:00.123456789Z"},
		{"t2", "openai/gpt-5", "failed", `{}`, "2026-11-02T01:00:00Z"},
		{"t3", "", "complete", `{"input_tokens":5,"output_tokens":1,"thinking_tokens":3}`, "2026-11-03T12:00:00Z"},
		{"t4", "openai/gpt-5", "complete", `{"input_tokens":1000}`, "2026-10-01T12:00:00Z"},
	} {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO turns (id, room_id, agent_id, message_id, model, status, usage, created_at)
			VALUES (?, 'r', 'a', 'm', ?, ?, ?, ?)`, r.id, r.model, r.status, r.usage, r.at); err != nil {
			t.Fatal(err)
		}
	}

	u, err := s.Summary(ctx, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), 8*60)
	if err != nil {
		t.Fatal(err)
	}
	if u.Totals.Turns != 3 || u.Totals.Failed != 1 || u.Totals.InputTokens != 105 || u.Totals.CacheReadTokens != 50 ||
		u.Totals.ThinkingTokens != 3 || u.Totals.Cost != 0.25 {
		t.Fatalf("totals %+v", u.Totals)
	}
	if len(u.Days) != 2 || u.Days[0].Day != "2026-11-02" || u.Days[0].Turns != 2 || u.Days[1].Day != "2026-11-03" {
		t.Fatalf("days %+v", u.Days)
	}
	if len(u.Models) != 2 || u.Models[0].Model != "openai/gpt-5" || u.Models[0].Turns != 2 || u.Models[0].OutputTokens != 10 ||
		u.Models[1].Model != "" || u.Models[1].LastAt == nil {
		t.Fatalf("models %+v", u.Models)
	}

	// UTC puts the first turn on its own day; all time takes the old turn.
	u, err = s.Summary(ctx, time.Time{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Days) != 4 || u.Days[0].Day != "2026-10-01" || u.Days[1].Day != "2026-11-01" || u.Totals.Turns != 4 {
		t.Fatalf("all-time days %+v", u.Days)
	}
}
