package gmail

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// ErrHistoryGone means Gmail no longer has the history from that ID (it
// keeps about a week); the caller must start over from the current one.
var ErrHistoryGone = errors.New("gmail: the history ID is too old")

// HistoryID returns the mailbox's current history ID.
func (c *Client) HistoryID(ctx context.Context, token string) (string, error) {
	var out struct {
		HistoryID string `json:"historyId"`
	}
	err := c.call(ctx, token, http.MethodGet, "profile", nil, nil, &out)
	return out.HistoryID, err
}

// LabelChange is a message whose labels changed, with all its labels now.
type LabelChange struct {
	ID       string
	ThreadID string
	Labels   []string
}

// Changes is what changed in a mailbox since a history ID.
type Changes struct {
	Labels    []LabelChange // the last state of each changed message, in order
	Deleted   []string
	HistoryID string // where the next sync starts
}

// historyPages caps one sync; a mailbox busier than this is caught up on
// the next sync.
const historyPages = 10

// History lists label changes and deletions since startID.
func (c *Client) History(ctx context.Context, token, startID string) (Changes, error) {
	type msg struct {
		ID       string   `json:"id"`
		ThreadID string   `json:"threadId"`
		LabelIDs []string `json:"labelIds"`
	}
	type change struct {
		Message msg `json:"message"`
	}
	var out Changes
	page := ""
	for i := 0; i < historyPages; i++ {
		v := url.Values{"startHistoryId": {startID}, "historyTypes": {"labelAdded", "labelRemoved", "messageDeleted"}, "maxResults": {"500"}}
		if page != "" {
			v.Set("pageToken", page)
		}
		var res struct {
			History []struct {
				LabelsAdded     []change `json:"labelsAdded"`
				LabelsRemoved   []change `json:"labelsRemoved"`
				MessagesDeleted []change `json:"messagesDeleted"`
			} `json:"history"`
			NextPageToken string `json:"nextPageToken"`
			HistoryID     string `json:"historyId"`
		}
		err := c.call(ctx, token, http.MethodGet, "history", v, nil, &res)
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
			return Changes{}, ErrHistoryGone
		}
		if err != nil {
			return Changes{}, err
		}
		for _, h := range res.History {
			for _, ch := range append(h.LabelsAdded, h.LabelsRemoved...) {
				out.Labels = append(out.Labels, LabelChange{ID: ch.Message.ID, ThreadID: ch.Message.ThreadID, Labels: ch.Message.LabelIDs})
			}
			for _, ch := range h.MessagesDeleted {
				out.Deleted = append(out.Deleted, ch.Message.ID)
			}
		}
		out.HistoryID = res.HistoryID
		if res.NextPageToken == "" {
			break
		}
		page = res.NextPageToken
	}
	return out, nil
}

// Attachment downloads one attachment's bytes.
func (c *Client) Attachment(ctx context.Context, token, messageID, attachmentID string) ([]byte, error) {
	var out struct {
		Data string `json:"data"`
	}
	if err := c.call(ctx, token, http.MethodGet, "messages/"+url.PathEscape(messageID)+"/attachments/"+url.PathEscape(attachmentID), nil, nil, &out); err != nil {
		return nil, err
	}
	b, err := base64.URLEncoding.DecodeString(out.Data)
	if err != nil {
		b, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(out.Data, "="))
	}
	return b, err
}
