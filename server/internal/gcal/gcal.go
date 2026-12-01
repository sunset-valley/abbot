// Package gcal calls the Google Calendar API for the Calendar connection.
// Linking the account and refreshing its tokens is the shared Google OAuth
// client's job (package gmail); this package only needs an access token.
package gcal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// DefaultAPIURL is Calendar's production endpoint.
const DefaultAPIURL = "https://www.googleapis.com/calendar/v3/"

// Scopes let the server read and change events on every calendar the owner
// can see, and list those calendars, but not create, share or delete
// calendars.
const (
	ScopeEvents       = "https://www.googleapis.com/auth/calendar.events"
	ScopeCalendarList = "https://www.googleapis.com/auth/calendar.calendarlist.readonly"
)

// Scopes is what the Calendar connection asks Google for.
var Scopes = []string{ScopeEvents, ScopeCalendarList}

// ErrUnauthorized means the access token was not accepted.
var ErrUnauthorized = errors.New("google calendar did not accept the access token")

// Client calls the Calendar API.
type Client struct {
	APIURL string // DefaultAPIURL in production; ends with a slash
	HTTP   *http.Client
}

// New returns a client for Google's production endpoint.
func New() *Client { return &Client{APIURL: DefaultAPIURL} }

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// APIError is an error the Calendar API reported.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("google calendar: %s (%d)", e.Message, e.Status)
}

func (c *Client) call(ctx context.Context, token, method, path string, query url.Values, body, out any) error {
	u := c.APIURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&e)
		if e.Error.Message == "" {
			e.Error.Message = res.Status
		}
		return &APIError{Status: res.StatusCode, Message: e.Error.Message}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out)
}

// Calendar is one entry of the owner's calendar list.
type Calendar struct {
	ID         string `json:"id"`
	Summary    string `json:"summary"`
	Override   string `json:"summaryOverride"`
	TimeZone   string `json:"timeZone"`
	AccessRole string `json:"accessRole"` // owner, writer, reader, freeBusyReader
	Primary    bool   `json:"primary"`
	Selected   bool   `json:"selected"` // shown in the owner's Calendar
	Hidden     bool   `json:"hidden"`
}

// Name is the calendar's name as the owner sees it.
func (c Calendar) Name() string {
	if c.Override != "" {
		return c.Override
	}
	return c.Summary
}

// Writable reports whether events on it can be changed.
func (c Calendar) Writable() bool { return c.AccessRole == "owner" || c.AccessRole == "writer" }

// Primary returns the owner's primary calendar, whose ID is the account's
// email address.
func (c *Client) Primary(ctx context.Context, token string) (Calendar, error) {
	var out Calendar
	if err := c.call(ctx, token, http.MethodGet, "users/me/calendarList/primary", nil, nil, &out); err != nil {
		return Calendar{}, err
	}
	if out.ID == "" {
		return Calendar{}, errors.New("google calendar: the primary calendar has no ID")
	}
	return out, nil
}

// Calendars lists the calendars in the owner's list.
func (c *Client) Calendars(ctx context.Context, token string) ([]Calendar, error) {
	var all []Calendar
	page := ""
	for range 10 {
		v := url.Values{"maxResults": {"250"}}
		if page != "" {
			v.Set("pageToken", page)
		}
		var out struct {
			Items         []Calendar `json:"items"`
			NextPageToken string     `json:"nextPageToken"`
		}
		if err := c.call(ctx, token, http.MethodGet, "users/me/calendarList", v, nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Items...)
		if page = out.NextPageToken; page == "" {
			break
		}
	}
	return all, nil
}

// EventTime is an event's start or end: DateTime for a timed event, Date
// (YYYY-MM-DD) for an all-day one, whose end date is exclusive.
type EventTime struct {
	DateTime string `json:"dateTime,omitempty"` // RFC 3339
	Date     string `json:"date,omitempty"`
	TimeZone string `json:"timeZone,omitempty"`
}

// Time is the instant, or midnight in loc for an all-day date.
func (t EventTime) Time(loc *time.Location) time.Time {
	if t.DateTime != "" {
		v, _ := time.Parse(time.RFC3339, t.DateTime)
		return v
	}
	v, _ := time.ParseInLocation("2006-01-02", t.Date, loc)
	return v
}

// Attendee is one guest of an event.
type Attendee struct {
	Email          string `json:"email"`
	DisplayName    string `json:"displayName,omitempty"`
	ResponseStatus string `json:"responseStatus,omitempty"` // needsAction, declined, tentative, accepted
	Self           bool   `json:"self,omitempty"`
	Organizer      bool   `json:"organizer,omitempty"`
	Optional       bool   `json:"optional,omitempty"`
}

// Event is one calendar event, or one instance of a recurring one.
type Event struct {
	ID               string     `json:"id"`
	Status           string     `json:"status"` // confirmed, tentative, cancelled
	HTMLLink         string     `json:"htmlLink"`
	Summary          string     `json:"summary"`
	Description      string     `json:"description"`
	Location         string     `json:"location"`
	Start            EventTime  `json:"start"`
	End              EventTime  `json:"end"`
	Recurrence       []string   `json:"recurrence"`
	RecurringEventID string     `json:"recurringEventId"`
	Attendees        []Attendee `json:"attendees"`
	Organizer        struct {
		Email       string `json:"email"`
		DisplayName string `json:"displayName"`
		Self        bool   `json:"self"`
	} `json:"organizer"`
	HangoutLink  string `json:"hangoutLink"`
	EventType    string `json:"eventType"`    // default, outOfOffice, focusTime, workingLocation, …
	Transparency string `json:"transparency"` // "transparent" when it does not block time
}

// EventsQuery picks events: those overlapping [Min, Max), matching Q.
type EventsQuery struct {
	Min, Max  time.Time
	Q         string
	Limit     int // most events to return
	TimeZone  string
	PageToken string
}

// EventsPage is one page of events, ordered by start.
type EventsPage struct {
	Items         []Event `json:"items"`
	NextPageToken string  `json:"nextPageToken"`
	TimeZone      string  `json:"timeZone"`
}

// Events lists events on one calendar, with recurring events expanded into
// their instances.
func (c *Client) Events(ctx context.Context, token, calendarID string, q EventsQuery) (EventsPage, error) {
	v := url.Values{"singleEvents": {"true"}, "orderBy": {"startTime"}}
	if !q.Min.IsZero() {
		v.Set("timeMin", q.Min.Format(time.RFC3339))
	}
	if !q.Max.IsZero() {
		v.Set("timeMax", q.Max.Format(time.RFC3339))
	}
	if q.Q != "" {
		v.Set("q", q.Q)
	}
	if q.Limit > 0 {
		v.Set("maxResults", fmt.Sprint(q.Limit))
	}
	if q.TimeZone != "" {
		v.Set("timeZone", q.TimeZone)
	}
	if q.PageToken != "" {
		v.Set("pageToken", q.PageToken)
	}
	var out EventsPage
	err := c.call(ctx, token, http.MethodGet, "calendars/"+url.PathEscape(calendarID)+"/events", v, nil, &out)
	return out, err
}

// Event fetches one event.
func (c *Client) Event(ctx context.Context, token, calendarID, eventID string) (Event, error) {
	var out Event
	err := c.call(ctx, token, http.MethodGet, eventPath(calendarID, eventID), nil, nil, &out)
	return out, err
}

func eventPath(calendarID, eventID string) string {
	return "calendars/" + url.PathEscape(calendarID) + "/events/" + url.PathEscape(eventID)
}

// SendUpdates says whom Google emails about a change: "all" guests, or
// "none".
func sendUpdates(notify bool) url.Values {
	if notify {
		return url.Values{"sendUpdates": {"all"}}
	}
	return url.Values{"sendUpdates": {"none"}}
}

// Insert creates an event from its fields (the Calendar API's event
// resource).
func (c *Client) Insert(ctx context.Context, token, calendarID string, fields map[string]any, notify bool) (Event, error) {
	var out Event
	err := c.call(ctx, token, http.MethodPost, "calendars/"+url.PathEscape(calendarID)+"/events", sendUpdates(notify), fields, &out)
	return out, err
}

// Patch changes only the given fields of an event.
func (c *Client) Patch(ctx context.Context, token, calendarID, eventID string, fields map[string]any, notify bool) (Event, error) {
	var out Event
	err := c.call(ctx, token, http.MethodPatch, eventPath(calendarID, eventID), sendUpdates(notify), fields, &out)
	return out, err
}

// Delete removes an event (it goes to the calendar's trash for 30 days).
func (c *Client) Delete(ctx context.Context, token, calendarID, eventID string, notify bool) error {
	return c.call(ctx, token, http.MethodDelete, eventPath(calendarID, eventID), sendUpdates(notify), nil, nil)
}
