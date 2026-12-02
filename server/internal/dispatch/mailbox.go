package dispatch

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// The mail app: every Gmail connection's inbox is polled into the mail
// cache every five minutes, and the web app reads its inbox from the cache
// only. The owner may ask for a poll now, at most once a minute; the limit
// is shared by every client.

// Mail app events.
const (
	// EventMailPolled tells clients an inbox poll finished, so they reload
	// the inbox from the cache.
	EventMailPolled = "mail.polled"
	// EventMailNew announces unread inbox mail received since the last
	// poll, one event per connection.
	EventMailNew = "mail.new"
)

const (
	mailPollEvery    = 5 * time.Minute
	mailRefreshEvery = time.Minute // default MailRefreshEvery
	mailPollList     = 50          // newest inbox messages listed per poll
	mailPollTimeout  = 90 * time.Second
	mailNewMax       = 20 // messages named in one mail.new event
)

// ErrRefreshTooSoon means the inbox was polled less than a minute ago.
var ErrRefreshTooSoon = errors.New("the inbox was checked less than a minute ago")

// MailPollState is when the inboxes were last polled and when the owner may
// ask again.
type MailPollState struct {
	PolledAt      time.Time `json:"polled_at"`
	NextRefreshAt time.Time `json:"next_refresh_at"`
	NextPollAt    time.Time `json:"next_poll_at"`
}

// NewMail is one message on a mail.new event.
type NewMail struct {
	ID         string    `json:"id"`
	From       string    `json:"from"`
	Subject    string    `json:"subject"`
	Snippet    string    `json:"snippet"`
	ReceivedAt time.Time `json:"received_at"`
}

// mailbox is the poll's state; mu is held for a whole poll, so polls never
// overlap.
type mailbox struct {
	mu chan struct{} // held for a whole poll; a channel, so waiting can be cancelled

	st       sync.Mutex
	every    time.Duration // the owner's polls, at most this often
	polledAt time.Time     // when the last poll started
	next     time.Time     // when the next scheduled poll is due
}

func (d *Dispatcher) mailboxState() *mailbox {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.mailbox == nil {
		d.mailbox = &mailbox{mu: make(chan struct{}, 1), every: d.refreshEvery()}
	}
	return d.mailbox
}

// MailPollInfo returns when the inboxes were last polled.
func (d *Dispatcher) MailPollInfo() MailPollState {
	return d.mailboxState().info()
}

func (d *Dispatcher) refreshEvery() time.Duration {
	if d.MailRefreshEvery > 0 {
		return d.MailRefreshEvery
	}
	return mailRefreshEvery
}

func (mb *mailbox) info() MailPollState {
	mb.st.Lock()
	defer mb.st.Unlock()
	st := MailPollState{PolledAt: mb.polledAt, NextPollAt: mb.next}
	if !mb.polledAt.IsZero() {
		st.NextRefreshAt = mb.polledAt.Add(mb.every)
	}
	return st
}

// recent reports a poll within the refresh limit (a minute).
func (mb *mailbox) recent() bool {
	mb.st.Lock()
	defer mb.st.Unlock()
	return !mb.polledAt.IsZero() && time.Since(mb.polledAt) < mb.every
}

// RefreshMail polls every inbox now, as the owner asked, unless one was
// polled less than a minute ago (ErrRefreshTooSoon, with the state saying
// when to ask again). A poll already running is waited for instead.
func (d *Dispatcher) RefreshMail(ctx context.Context) (MailPollState, error) {
	mb := d.mailboxState()
	select {
	case mb.mu <- struct{}{}:
	case <-ctx.Done():
		return MailPollState{}, ctx.Err()
	}
	defer func() { <-mb.mu }()
	mb.st.Lock()
	mb.every = d.refreshEvery()
	mb.st.Unlock()
	if mb.recent() {
		return mb.info(), ErrRefreshTooSoon
	}
	d.pollLocked(ctx, mb)
	return mb.info(), nil
}

// RunMailPoll polls every inbox now and then every five minutes until ctx
// ends.
func (d *Dispatcher) RunMailPoll(ctx context.Context) {
	if d.Gmail == nil {
		return
	}
	mb := d.mailboxState()
	t := time.NewTicker(mailPollEvery)
	defer t.Stop()
	for {
		select {
		case mb.mu <- struct{}{}:
			// A poll the owner asked for in the last minute stands in for this one.
			if !mb.recent() {
				d.pollLocked(ctx, mb)
			}
			mb.st.Lock()
			mb.next = time.Now().Add(mailPollEvery)
			mb.st.Unlock()
			<-mb.mu
		case <-ctx.Done():
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// pollLocked polls every Gmail connection; mb.mu is held.
func (d *Dispatcher) pollLocked(ctx context.Context, mb *mailbox) {
	mb.st.Lock()
	mb.polledAt = time.Now()
	mb.st.Unlock()
	if d.Gmail != nil {
		conns, err := d.store.Connections(ctx)
		if err != nil {
			d.logger.Error("mail.poll_failed", "error", err)
		}
		for _, c := range conns {
			if c.Kind != store.ConnGmail || c.Status != store.ConnOK {
				continue
			}
			cctx, cancel := context.WithTimeout(ctx, mailPollTimeout)
			if err := d.pollInbox(cctx, c); err != nil {
				d.logger.Warn("mail.poll_failed", "connection", c.ID, "error", err)
			}
			cancel()
		}
	}
	d.hub.Publish(hub.Event{Type: EventMailPolled, Data: mb.info()})
}

// pollInbox brings one connection's cached inbox up to date: label changes
// and deletions from Gmail's history, then the newest inbox messages. Unread
// mail received after the last poll's newest message is announced; the
// first poll only sets that mark.
func (d *Dispatcher) pollInbox(ctx context.Context, c store.Connection) error {
	var listed []store.MailMessage
	err := d.ownerGmail(ctx, c, func(tok string) error {
		if err := d.trySync(ctx, tok, c.ID); err != nil {
			return err
		}
		res, err := d.Gmail.List(ctx, tok, "in:inbox", mailPollList, "")
		if err != nil {
			return err
		}
		var ids []string
		for _, m := range res.Messages {
			ids = append(ids, m.ID)
		}
		have, _, err := d.cachedMail(ctx, tok, c.ID, ids)
		if err != nil {
			return err
		}
		listed = listed[:0]
		for _, id := range ids {
			if m, ok := have[id]; ok {
				listed = append(listed, m)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	p, err := d.store.GetMailPoll(ctx, c.ID)
	if err != nil {
		return err
	}
	first := p.Mark.IsZero()
	mark := p.Mark
	var fresh []NewMail
	var freshIDs []string
	for _, m := range listed {
		if !m.ReceivedAt.After(p.Mark) {
			continue
		}
		if m.ReceivedAt.After(mark) {
			mark = m.ReceivedAt
		}
		if first || !m.HasLabel("UNREAD") || !m.HasLabel("INBOX") {
			continue
		}
		freshIDs = append(freshIDs, m.ID)
		if len(fresh) < mailNewMax {
			fresh = append(fresh, NewMail{ID: m.ID, From: m.From, Subject: m.Subject, Snippet: truncateRunes(m.Snippet, 160), ReceivedAt: m.ReceivedAt})
		}
	}
	if first && mark.IsZero() {
		mark = time.Now() // an empty inbox: mail from now on is new
	}
	if err := d.store.SetMailPoll(ctx, c.ID, store.MailPoll{Mark: mark, PolledAt: time.Now()}); err != nil {
		return err
	}
	if len(fresh) > 0 {
		d.logger.Info("mail.new", "connection", c.ID, "messages", len(freshIDs))
		d.hub.Publish(hub.Event{Type: EventMailNew, Data: map[string]any{
			"connection_id": c.ID, "account": c.Account, "count": len(freshIDs), "messages": fresh,
		}})
	}
	return nil
}
