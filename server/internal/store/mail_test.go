package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMailCache(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.SaveConnection(ctx, Connection{Kind: ConnGmail, Account: "me@example.com", RefreshToken: "rt"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	m := MailMessage{ConnectionID: c.ID, ID: "m1", ThreadID: "t1", ReceivedAt: now.Add(-time.Hour), From: "Ann", Subject: "Hi", Labels: []string{"INBOX", "UNREAD"}}
	if err := s.SaveMail(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := s.JudgeMail(ctx, c.ID, "m1", true, "Ann says hi", "Mia"); err != nil {
		t.Fatal(err)
	}
	// A later fetch with the body keeps the judgement; one without keeps the body.
	m.HasBody, m.BodyText, m.Labels = true, "hello", []string{"INBOX"}
	s.SaveMail(ctx, m)
	m.HasBody, m.BodyText = false, ""
	s.SaveMail(ctx, m)
	got, err := s.GetMail(ctx, c.ID, "m1")
	if err != nil || !got.HasBody || got.BodyText != "hello" || got.Important == nil || !*got.Important || got.Summary != "Ann says hi" || got.HasLabel("UNREAD") {
		t.Fatalf("got %+v %v", got, err)
	}
	s.ChangeMailLabels(ctx, c.ID, []string{"m1", "uncached"}, []string{"STARRED"}, []string{"INBOX"})
	if got, _ := s.GetMail(ctx, c.ID, "m1"); strings.Join(got.Labels, ",") != "STARRED" {
		t.Fatalf("labels %v", got.Labels)
	}

	old := MailMessage{ConnectionID: c.ID, ID: "old", ReceivedAt: now.Add(-MailKeep - time.Hour)}
	s.SaveMail(ctx, old)
	if n, err := s.PruneMail(ctx, now.Add(-MailKeep)); err != nil || n != 1 {
		t.Fatalf("pruned %d %v", n, err)
	}
	if ids, _ := s.RecentMailIDs(ctx, c.ID, now.Add(-24*time.Hour), 10); len(ids) != 1 || ids[0] != "m1" {
		t.Fatalf("recent %v", ids)
	}
	if err := s.DeleteConnection(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetMail(ctx, c.ID, "m1"); err == nil {
		t.Fatal("cache outlived its connection")
	}
}

func TestCardText(t *testing.T) {
	m := Message{Body: "Here you go.", Cards: []Card{{Account: "me@example.com", Title: "Unread", Items: []CardItem{
		{From: "Ann", Subject: "Lunch", Important: true, Summary: "Move to Friday?"}, {From: "News", Subject: "Weekly"}}}}}
	want := "[Unread · me@example.com · 2 messages]\n• (important) Ann — Lunch — Move to Friday?\n• News — Weekly"
	if got := m.CardsText(); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestInboxMail(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.SaveConnection(ctx, Connection{Kind: ConnGmail, Account: "a@example.com", RefreshToken: "rt"})
	b, _ := s.SaveConnection(ctx, Connection{Kind: ConnGmail, Account: "b@example.com", RefreshToken: "rt"})
	now := time.Now()
	for _, m := range []MailMessage{
		{ConnectionID: a.ID, ID: "a1", ReceivedAt: now.Add(-1 * time.Minute), Labels: []string{"INBOX", "UNREAD"}},
		{ConnectionID: b.ID, ID: "b1", ReceivedAt: now.Add(-2 * time.Minute), Labels: []string{"INBOX"}, HasBody: true, BodyText: "long"},
		{ConnectionID: a.ID, ID: "a2", ReceivedAt: now.Add(-3 * time.Minute), Labels: []string{"SENT"}},
		{ConnectionID: b.ID, ID: "b2", ReceivedAt: now.Add(-4 * time.Minute), Labels: []string{"UNREAD", "INBOX"}},
	} {
		if err := s.SaveMail(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(ms []MailMessage) string {
		var out []string
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return strings.Join(out, ",")
	}
	all, err := s.InboxMail(ctx, "", time.Time{}, 10, false)
	if err != nil || ids(all) != "a1,b1,b2" || all[1].BodyText != "" {
		t.Fatalf("all: %s %v", ids(all), err)
	}
	if got, _ := s.InboxMail(ctx, b.ID, all[1].ReceivedAt, 10, false); ids(got) != "b2" {
		t.Fatalf("b before b1: %s", ids(got))
	}
	if got, _ := s.InboxMail(ctx, "", time.Time{}, 10, true); ids(got) != "a1,b2" {
		t.Fatalf("unread only: %s", ids(got))
	}
	if n, _ := s.InboxUnread(ctx); n[a.ID] != 1 || n[b.ID] != 1 {
		t.Fatalf("unread %v", n)
	}
	if p, err := s.GetMailPoll(ctx, a.ID); err != nil || !p.Mark.IsZero() {
		t.Fatalf("poll %+v %v", p, err)
	}
	s.SetMailPoll(ctx, a.ID, MailPoll{Mark: now, PolledAt: now})
	if p, _ := s.GetMailPoll(ctx, a.ID); !p.Mark.Equal(now) {
		t.Fatalf("mark %v", p.Mark)
	}
}
