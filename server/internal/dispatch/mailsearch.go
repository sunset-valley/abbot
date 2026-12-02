package dispatch

import (
	"context"
	"errors"

	"github.com/sunset-valley/abbot/server/internal/store"
)

// MailSearchMax caps one page of the mail app's search in one account:
// every hit not yet cached costs a Gmail fetch.
const MailSearchMax = 25

// MailSearchPage is one page of a Gmail search in one account.
type MailSearchPage struct {
	// Messages in Gmail's order (newest first), with what the cache knows.
	Messages []store.MailMessage
	// Next is Gmail's token for the next page; empty on the last.
	Next string
}

// MailSearch runs a Gmail search over all of one account's mail (Gmail
// leaves out spam and trash unless the query asks for them) and returns
// the page's messages, caching their headers and labels on the way.
func (d *Dispatcher) MailSearch(ctx context.Context, connID, query string, max int, page string) (MailSearchPage, error) {
	c, err := d.gmailConnection(ctx, connID)
	if err != nil {
		return MailSearchPage{}, err
	}
	if max <= 0 || max > MailSearchMax {
		max = MailSearchMax
	}
	var out MailSearchPage
	err = d.ownerGmail(ctx, c, func(tok string) error {
		list, err := d.Gmail.List(ctx, tok, query, max, page)
		if err != nil {
			return err
		}
		out = MailSearchPage{Next: list.NextPageToken}
		if len(list.Messages) == 0 {
			return nil
		}
		if err := d.trySync(ctx, tok, c.ID); err != nil {
			return err
		}
		ids := make([]string, len(list.Messages))
		for i, m := range list.Messages {
			ids[i] = m.ID
		}
		have, failed, err := d.cachedMail(ctx, tok, c.ID, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if m, ok := have[id]; ok {
				out.Messages = append(out.Messages, m)
			}
		}
		if len(out.Messages) == 0 && len(failed) > 0 {
			errs := make([]error, 0, len(failed))
			for _, e := range failed {
				errs = append(errs, e)
			}
			return errors.Join(errs...)
		}
		return nil
	})
	return out, err
}
