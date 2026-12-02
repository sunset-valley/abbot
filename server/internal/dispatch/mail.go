package dispatch

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sunset-valley/abbot/server/internal/gmail"
	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// EventGmailChanged tells clients cached mail changed (labels, a
// judgement), naming the connection and messages.
const EventGmailChanged = "gmail.changed"

const (
	mailSyncEvery   = time.Minute // labels are synced at most this often
	mailMaxCard     = 25
	mailMaxSummary  = 200     // characters
	mailMaxPart     = 1 << 20 // bytes of a cached text or HTML body
	mailMaxInline   = 10      // cid: images inlined per message
	mailMaxImage    = 512 << 10
	mailResyncSince = 14 * 24 * time.Hour // when history is gone, recheck labels of mail this recent
	mailResyncMax   = 500
	mailPruneEvery  = 24 * time.Hour
)

// ErrNoGmail means Gmail is not configured or the connection is not Gmail.
var ErrNoGmail = errors.New("no such Gmail connection")

// ErrReconnect means Google refused the connection's refresh token.
var ErrReconnect = errors.New("the connection needs to be reconnected")

func cacheable(t time.Time) bool {
	return !t.IsZero() && time.Since(t) < store.MailKeep
}

// mailRecord is a fetched message's headers and labels.
func mailRecord(connID string, m *gmail.Message) store.MailMessage {
	p := &m.Payload
	return store.MailMessage{
		ConnectionID: connID, ID: m.ID, ThreadID: m.ThreadID, ReceivedAt: m.Time(),
		From: gmail.DecodeHeader(p.Header("From")), To: gmail.DecodeHeader(p.Header("To")),
		Cc: gmail.DecodeHeader(p.Header("Cc")), Subject: gmail.DecodeHeader(p.Header("Subject")),
		Snippet: html.UnescapeString(m.Snippet), Labels: m.LabelIDs,
	}
}

func capBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// mailRecordFull is a message fetched in full: headers, text, sanitized
// HTML, and attachment names. With inline, its cid: images are fetched and
// inlined too; agents' reads skip that, since only the owner sees images.
func (d *Dispatcher) mailRecordFull(ctx context.Context, tok, connID string, m *gmail.Message, inline bool) store.MailMessage {
	rec := mailRecord(connID, m)
	c := m.Content()
	rec.HasBody = true
	rec.BodyText = capBytes(c.Plain, mailMaxPart)
	if h := c.HTML; h != "" {
		if inline && len(c.Inline) > 0 && strings.Contains(strings.ToLower(h), "cid:") {
			h = gmail.InlineImages(h, d.inlineImages(ctx, tok, m.ID, c.Inline))
		}
		if h = gmail.SanitizeHTML(h); len(h) <= mailMaxPart {
			rec.BodyHTML = h
		}
	}
	if rec.BodyText == "" && rec.BodyHTML == "" && c.HTML != "" {
		rec.BodyText = capBytes(gmail.HTMLText(c.HTML), mailMaxPart)
	}
	for _, a := range c.Attachments {
		rec.Attachments = append(rec.Attachments, store.MailAttachment{Filename: a.Filename, MimeType: a.MimeType, Size: a.Size})
	}
	return rec
}

// inlineImages turns a message's cid: images into data: URLs, within a
// byte budget.
func (d *Dispatcher) inlineImages(ctx context.Context, tok, msgID string, parts []gmail.Inline) map[string]string {
	out := map[string]string{}
	total := 0
	for _, in := range parts[:min(len(parts), mailMaxInline)] {
		var raw []byte
		switch {
		case in.Data != "":
			b, err := base64.URLEncoding.DecodeString(in.Data)
			if err != nil {
				b, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(in.Data, "="))
			}
			if err != nil {
				continue
			}
			raw = b
		case in.AttachmentID != "" && in.Size <= mailMaxImage:
			b, err := d.Gmail.Attachment(ctx, tok, msgID, in.AttachmentID)
			if err != nil {
				continue
			}
			raw = b
		default:
			continue
		}
		u := "data:" + in.MimeType + ";base64," + base64.StdEncoding.EncodeToString(raw)
		if total += len(u); total > mailMaxPart/2 {
			break
		}
		out[in.ContentID] = u
	}
	return out
}

// mailText is a cached message's text for an agent.
func mailText(m store.MailMessage) string {
	if strings.TrimSpace(m.BodyText) != "" {
		return m.BodyText
	}
	return gmail.HTMLText(m.BodyHTML)
}

// fetchMail gets messages in parallel, five at a time.
func (d *Dispatcher) fetchMail(ctx context.Context, tok string, ids []string, format string) ([]gmail.Message, []error) {
	msgs := make([]gmail.Message, len(ids))
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			msgs[i], errs[i] = d.Gmail.Get(ctx, tok, id, format)
		}()
	}
	wg.Wait()
	return msgs, errs
}

func isNotFound(err error) bool {
	var apiErr *gmail.APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

func firstUnauthorized(errs []error) error {
	for _, err := range errs {
		if errors.Is(err, gmail.ErrUnauthorized) {
			return err
		}
	}
	return nil
}

func (d *Dispatcher) publishMail(connID string, ids []string) {
	if len(ids) == 0 {
		return
	}
	d.hub.Publish(hub.Event{Type: EventGmailChanged, Data: map[string]any{"connection_id": connID, "ids": ids}})
}

// cachedMail returns the messages for ids, from the cache where it has
// them and fetched (metadata only) where not, caching what is recent
// enough. Messages Gmail does not have are left out of the map and their
// errors returned by ID.
func (d *Dispatcher) cachedMail(ctx context.Context, tok, connID string, ids []string) (map[string]store.MailMessage, map[string]error, error) {
	have, err := d.store.MailByID(ctx, connID, ids)
	if err != nil {
		return nil, nil, err
	}
	var missing []string
	for _, id := range ids {
		if _, ok := have[id]; !ok && !slices.Contains(missing, id) {
			missing = append(missing, id)
		}
	}
	failed := map[string]error{}
	if len(missing) == 0 {
		return have, failed, nil
	}
	msgs, errs := d.fetchMail(ctx, tok, missing, "metadata")
	if err := firstUnauthorized(errs); err != nil {
		return nil, nil, err
	}
	for i := range msgs {
		if errs[i] != nil {
			failed[missing[i]] = errs[i]
			continue
		}
		rec := mailRecord(connID, &msgs[i])
		if cacheable(rec.ReceivedAt) {
			if err := d.store.SaveMail(ctx, rec); err != nil {
				return nil, nil, err
			}
		}
		have[rec.ID] = rec
	}
	return have, failed, nil
}

// syncMail brings the cached labels up to date from Gmail's history, at
// most once a minute unless forced.
func (d *Dispatcher) syncMail(ctx context.Context, tok, connID string, force bool) error {
	l := d.connLock("mail|" + connID)
	l.Lock()
	defer l.Unlock()
	st, err := d.store.GetMailSync(ctx, connID)
	if err != nil {
		return err
	}
	if !force && time.Since(st.SyncedAt) < mailSyncEvery {
		return nil
	}
	if st.HistoryID == "" {
		id, err := d.Gmail.HistoryID(ctx, tok)
		if err != nil {
			return err
		}
		return d.store.SetMailSync(ctx, connID, store.MailSync{HistoryID: id, SyncedAt: time.Now()})
	}
	ch, err := d.Gmail.History(ctx, tok, st.HistoryID)
	if errors.Is(err, gmail.ErrHistoryGone) {
		return d.resyncMail(ctx, tok, connID)
	}
	if err != nil {
		return err
	}
	var changed []string
	for _, c := range ch.Labels {
		if err := d.store.SetMailLabels(ctx, connID, c.ID, c.Labels); err != nil {
			return err
		}
		if !slices.Contains(changed, c.ID) {
			changed = append(changed, c.ID)
		}
	}
	if err := d.store.DeleteMail(ctx, connID, ch.Deleted); err != nil {
		return err
	}
	if ch.HistoryID != "" {
		st.HistoryID = ch.HistoryID
	}
	st.SyncedAt = time.Now()
	if err := d.store.SetMailSync(ctx, connID, st); err != nil {
		return err
	}
	d.publishMail(connID, append(changed, ch.Deleted...))
	return nil
}

// resyncMail starts label syncing over when Gmail dropped the history:
// the labels of recent cached mail are fetched again; older mail keeps
// the labels it had.
func (d *Dispatcher) resyncMail(ctx context.Context, tok, connID string) error {
	id, err := d.Gmail.HistoryID(ctx, tok)
	if err != nil {
		return err
	}
	recent, err := d.store.RecentMailIDs(ctx, connID, time.Now().Add(-mailResyncSince), mailResyncMax)
	if err != nil {
		return err
	}
	msgs, errs := d.fetchMail(ctx, tok, recent, "minimal")
	if err := firstUnauthorized(errs); err != nil {
		return err
	}
	var gone []string
	for i := range msgs {
		switch {
		case errs[i] == nil:
			d.store.SetMailLabels(ctx, connID, recent[i], msgs[i].LabelIDs)
		case isNotFound(errs[i]):
			gone = append(gone, recent[i])
		}
	}
	d.store.DeleteMail(ctx, connID, gone)
	d.logger.Info("mail.resynced", "connection", connID, "messages", len(recent))
	if err := d.store.SetMailSync(ctx, connID, store.MailSync{HistoryID: id, SyncedAt: time.Now()}); err != nil {
		return err
	}
	d.publishMail(connID, recent)
	return nil
}

// trySync syncs labels; only a refused token is an error, since stale
// labels are better than no answer.
func (d *Dispatcher) trySync(ctx context.Context, tok, connID string) error {
	err := d.syncMail(ctx, tok, connID, false)
	if errors.Is(err, gmail.ErrUnauthorized) {
		return err
	}
	if err != nil {
		d.logger.Warn("mail.sync_failed", "connection", connID, "error", err)
	}
	return nil
}

// ---- gmail_show ----

type showItem struct {
	MessageID string `json:"message_id"`
	Important bool   `json:"important"`
	Summary   string `json:"summary"`
}

func (d *Dispatcher) gmailShow(ctx context.Context, t *turn, agentName string, c store.AgentConnection, tok, title string, items []showItem) (string, error) {
	if len(items) == 0 || len(items) > mailMaxCard {
		return "", fmt.Errorf("give 1 to %d items", mailMaxCard)
	}
	if t.messageID == "" {
		return "", errors.New("this turn has no message to show a card in")
	}
	var wanted []string
	seen := map[string]bool{}
	var uniq []showItem
	for _, it := range items {
		it.MessageID = strings.TrimSpace(it.MessageID)
		if it.MessageID == "" || seen[it.MessageID] {
			continue
		}
		seen[it.MessageID] = true
		uniq = append(uniq, it)
		wanted = append(wanted, it.MessageID)
	}
	if len(uniq) == 0 {
		return "", errors.New("give message IDs from gmail_search")
	}
	mail, failed, err := d.cachedMail(ctx, tok, c.ID, wanted)
	if err != nil {
		return "", err
	}
	if len(failed) > 0 {
		var bad []string
		for id := range failed {
			bad = append(bad, id)
		}
		slices.Sort(bad)
		return "", fmt.Errorf("no message %s in %s; use IDs from gmail_search", strings.Join(bad, ", "), c.Account)
	}
	card := store.Card{ID: ids.New("card"), Kind: store.CardGmail, ConnectionID: c.ID, Account: c.Account, Title: truncateRunes(strings.TrimSpace(title), 80)}
	var judged []string
	for _, it := range uniq {
		m := mail[it.MessageID]
		summary := truncateRunes(strings.Join(strings.Fields(it.Summary), " "), mailMaxSummary)
		if cacheable(m.ReceivedAt) {
			if err := d.store.JudgeMail(ctx, c.ID, m.ID, it.Important, summary, agentName); err == nil {
				judged = append(judged, m.ID)
			}
		}
		card.Items = append(card.Items, store.CardItem{
			ID: m.ID, ThreadID: m.ThreadID, From: m.From, Subject: m.Subject, ReceivedAt: m.ReceivedAt,
			Important: it.Important, Summary: summary,
		})
	}
	msg, err := d.store.AddMessageCard(ctx, t.messageID, card)
	if err != nil {
		return "", err
	}
	d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: msg})
	d.publishMail(c.ID, judged)
	return fmt.Sprintf("Showed the owner a card of %d messages from %s. They can open each one, mark them read and star them there, "+
		"so don't list them again in your reply; add only what the card doesn't say.", len(card.Items), c.Account), nil
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// ---- The owner's mail actions ----

// MailItem is the live state of one message on a card.
type MailItem struct {
	Cached    bool   `json:"cached"`
	Unread    bool   `json:"unread"`
	Starred   bool   `json:"starred"`
	Inbox     bool   `json:"inbox"`
	Important *bool  `json:"important,omitempty"`
	Summary   string `json:"summary,omitempty"`
}

// MailState is the live state of a card's messages.
type MailState struct {
	Status   string              `json:"status"` // the connection's: ok or reconnect
	Messages map[string]MailItem `json:"messages"`
}

func (d *Dispatcher) gmailConnection(ctx context.Context, connID string) (store.Connection, error) {
	if d.Gmail == nil {
		return store.Connection{}, ErrNoGmail
	}
	c, err := d.store.GetConnection(ctx, connID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && c.Kind != store.ConnGmail) {
		return store.Connection{}, ErrNoGmail
	}
	return c, err
}

// ownerGmail runs fn with the connection's token, mapping a refused
// refresh token to ErrReconnect.
func (d *Dispatcher) ownerGmail(ctx context.Context, c store.Connection, fn func(tok string) error) error {
	if c.Status == store.ConnReconnect {
		return ErrReconnect
	}
	err := d.withToken(ctx, c.ID, fn)
	if errors.Is(err, ErrReconnect) {
		return ErrReconnect
	}
	return err
}

func (d *Dispatcher) mailState(ctx context.Context, c store.Connection, ids []string) (MailState, error) {
	have, err := d.store.MailByID(ctx, c.ID, ids)
	if err != nil {
		return MailState{}, err
	}
	c2, err := d.store.GetConnection(ctx, c.ID)
	if err == nil {
		c = c2
	}
	out := MailState{Status: c.Status, Messages: map[string]MailItem{}}
	for _, id := range ids {
		m, ok := have[id]
		if !ok {
			out.Messages[id] = MailItem{}
			continue
		}
		out.Messages[id] = MailItem{Cached: true, Unread: m.HasLabel("UNREAD"), Starred: m.HasLabel("STARRED"), Inbox: m.HasLabel("INBOX"), Important: m.Important, Summary: m.Summary}
	}
	return out, nil
}

// MailState returns the live state of messages, syncing labels first when
// due. A connection that needs reconnecting still answers from the cache.
func (d *Dispatcher) MailState(ctx context.Context, connID string, ids []string) (MailState, error) {
	c, err := d.gmailConnection(ctx, connID)
	if err != nil {
		return MailState{}, err
	}
	err = d.ownerGmail(ctx, c, func(tok string) error { return d.trySync(ctx, tok, c.ID) })
	if err != nil && !errors.Is(err, ErrReconnect) {
		d.logger.Warn("mail.state_sync_failed", "connection", c.ID, "error", err)
	}
	return d.mailState(ctx, c, ids)
}

// ownerLabels are the labels the owner may change from a card or the mail
// app: read, star, and archive (removing INBOX).
var ownerLabels = []string{"UNREAD", "STARRED", "INBOX"}

// MailModify adds and removes the owner's labels (UNREAD, STARRED, INBOX)
// on messages, as the owner: no agent grant is needed.
func (d *Dispatcher) MailModify(ctx context.Context, connID string, ids, add, remove []string) (MailState, error) {
	if len(ids) == 0 || len(ids) > gmailMaxModify {
		return MailState{}, fmt.Errorf("give 1 to %d message IDs", gmailMaxModify)
	}
	if len(add) == 0 && len(remove) == 0 {
		return MailState{}, errors.New("nothing to change")
	}
	for _, l := range append(slices.Clone(add), remove...) {
		if !slices.Contains(ownerLabels, l) {
			return MailState{}, fmt.Errorf("label %q can't be changed here; only UNREAD, STARRED and INBOX", l)
		}
	}
	c, err := d.gmailConnection(ctx, connID)
	if err != nil {
		return MailState{}, err
	}
	if err := d.ownerGmail(ctx, c, func(tok string) error { return d.Gmail.Modify(ctx, tok, ids, add, remove) }); err != nil {
		return MailState{}, err
	}
	if err := d.store.ChangeMailLabels(ctx, c.ID, ids, add, remove); err != nil {
		return MailState{}, err
	}
	d.publishMail(c.ID, ids)
	return d.mailState(ctx, c, ids)
}

// MailTrash moves messages to the trash, as the owner. Gmail keeps them
// there for 30 days.
func (d *Dispatcher) MailTrash(ctx context.Context, connID string, ids []string) (MailState, error) {
	if len(ids) == 0 || len(ids) > gmailMaxModify {
		return MailState{}, fmt.Errorf("give 1 to %d message IDs", gmailMaxModify)
	}
	c, err := d.gmailConnection(ctx, connID)
	if err != nil {
		return MailState{}, err
	}
	var done []string
	err = d.ownerGmail(ctx, c, func(tok string) error {
		for _, id := range ids {
			if slices.Contains(done, id) {
				continue
			}
			if err := d.Gmail.Trash(ctx, tok, id); err != nil && !isNotFound(err) {
				return err
			}
			done = append(done, id)
		}
		return nil
	})
	if len(done) > 0 {
		if err := d.store.ChangeMailLabels(ctx, c.ID, done, []string{"TRASH"}, []string{"INBOX", "UNREAD"}); err != nil {
			return MailState{}, err
		}
		d.publishMail(c.ID, done)
	}
	if err != nil {
		return MailState{}, err
	}
	return d.mailState(ctx, c, ids)
}

// MailBody is a message for the web app's preview: headers and body.
type MailBody struct {
	From         string                 `json:"from"`
	To           string                 `json:"to"`
	Cc           string                 `json:"cc"`
	Subject      string                 `json:"subject"`
	ReceivedAt   time.Time              `json:"received_at"`
	Text         string                 `json:"text"`
	HTML         string                 `json:"html"`
	RemoteImages bool                   `json:"remote_images"`
	Attachments  []store.MailAttachment `json:"attachments"`
}

// MailBody returns a message's body from the cache, fetching it in full
// once when nobody has opened it yet.
func (d *Dispatcher) MailBody(ctx context.Context, connID, id string) (MailBody, error) {
	c, err := d.gmailConnection(ctx, connID)
	if err != nil {
		return MailBody{}, err
	}
	m, err := d.store.GetMail(ctx, c.ID, id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return MailBody{}, err
	}
	// A body an agent read first has its cid: images still to inline.
	if err != nil || !m.HasBody || strings.Contains(strings.ToLower(m.BodyHTML), "cid:") {
		judged := m
		err = d.ownerGmail(ctx, c, func(tok string) error {
			full, err := d.Gmail.Get(ctx, tok, id, "full")
			if err != nil {
				return err
			}
			m = d.mailRecordFull(ctx, tok, c.ID, &full, true)
			if cacheable(m.ReceivedAt) {
				return d.store.SaveMail(ctx, m)
			}
			return nil
		})
		m.Important, m.Summary = judged.Important, judged.Summary
		if isNotFound(err) {
			return MailBody{}, store.ErrNotFound
		}
		if err != nil {
			return MailBody{}, err
		}
	}
	atts := m.Attachments
	if atts == nil {
		atts = []store.MailAttachment{}
	}
	return MailBody{From: m.From, To: m.To, Cc: m.Cc, Subject: m.Subject, ReceivedAt: m.ReceivedAt, Text: m.BodyText, HTML: m.BodyHTML, RemoteImages: gmail.HasRemoteImages(m.BodyHTML), Attachments: atts}, nil
}

// RunMail deletes cached mail past its keep once a day until ctx ends.
func (d *Dispatcher) RunMail(ctx context.Context) {
	t := time.NewTicker(mailPruneEvery)
	defer t.Stop()
	for {
		if n, err := d.store.PruneMail(ctx, time.Now().Add(-store.MailKeep)); err != nil {
			d.logger.Error("mail.prune_failed", "error", err)
		} else if n > 0 {
			d.logger.Info("mail.pruned", "messages", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
