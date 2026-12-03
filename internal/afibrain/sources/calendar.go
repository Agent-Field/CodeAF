package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/triage"
)

// CalendarBaseURL is Google Calendar's API root.
const CalendarBaseURL = "https://www.googleapis.com/calendar/v3"

// FullSyncLookback is how far back a full sync starts.
const FullSyncLookback = 24 * time.Hour

const maxCalendarPages = 20

// CalendarSource polls one calendar. The cursor is a Calendar sync token.
type CalendarSource struct {
	Client     *http.Client // the Google connection's client
	BaseURL    string       // CalendarBaseURL when empty; tests point it at a fake
	CalendarID string       // "primary" when empty
	Owner      string
	Now        func() time.Time
}

// Name is the source name.
func (c *CalendarSource) Name() string { return ab.SourceCalendar }

func (c *CalendarSource) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return CalendarBaseURL
}

func (c *CalendarSource) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Poll reads events changed since the sync token. The first poll (empty
// cursor) is a full sync from FullSyncLookback ago; a token Calendar no
// longer honours (410 Gone) starts a full sync again.
func (c *CalendarSource) Poll(ctx context.Context, cursor string) ([]ab.Signal, string, error) {
	if cursor != "" {
		sigs, next, err := c.list(ctx, url.Values{"syncToken": {cursor}})
		if !isStatus(err, http.StatusGone) {
			return sigs, next, err
		}
	}
	return c.list(ctx, url.Values{"timeMin": {c.now().Add(-FullSyncLookback).UTC().Format(time.RFC3339)}})
}

func (c *CalendarSource) list(ctx context.Context, base url.Values) ([]ab.Signal, string, error) {
	id := c.CalendarID
	if id == "" {
		id = "primary"
	}
	address := c.base() + "/calendars/" + url.PathEscape(id) + "/events?"
	var out []ab.Signal
	page := ""
	for n := 0; n < maxCalendarPages; n++ {
		// Recurring series come as one event (not expanded): an endless
		// series would otherwise keep a full sync from ever finishing.
		q := url.Values{"maxResults": {"250"}}
		for k, v := range base {
			q[k] = v
		}
		if page != "" {
			q.Set("pageToken", page)
		}
		var resp struct {
			Items         []calendarEvent `json:"items"`
			NextPageToken string          `json:"nextPageToken"`
			NextSyncToken string          `json:"nextSyncToken"`
		}
		if err := getJSON(ctx, c.Client, address+q.Encode(), "list calendar changes", &resp); err != nil {
			return nil, "", err
		}
		for _, e := range resp.Items {
			out = append(out, c.signal(e))
		}
		if resp.NextPageToken == "" {
			return out, resp.NextSyncToken, nil
		}
		page = resp.NextPageToken
	}
	return nil, "", fmt.Errorf("list calendar changes: more than %d pages", maxCalendarPages)
}

type calendarEvent struct {
	ID          string      `json:"id"`
	ETag        string      `json:"etag"`
	Status      string      `json:"status"`
	Summary     string      `json:"summary"`
	Description string      `json:"description"`
	Location    string      `json:"location"`
	Updated     string      `json:"updated"`
	HTMLLink    string      `json:"htmlLink"`
	Start       calendarAt  `json:"start"`
	End         calendarAt  `json:"end"`
	Organizer   calendarWho `json:"organizer"`
	Attendees   []struct {
		calendarWho
		Response string `json:"responseStatus"`
		Resource bool   `json:"resource"`
	} `json:"attendees"`
}

type calendarAt struct {
	DateTime string `json:"dateTime"`
	Date     string `json:"date"`
}

func (a calendarAt) String() string {
	if a.DateTime != "" {
		return a.DateTime
	}
	return a.Date
}

type calendarWho struct {
	Email string `json:"email"`
}

func (c *CalendarSource) signal(e calendarEvent) ab.Signal {
	sig := ab.Signal{
		Source: ab.SourceCalendar, ExternalID: e.ID, Version: e.ETag, ThreadKey: e.ID,
		Owner: c.Owner, Subject: e.Summary, Headers: map[string]string{},
	}
	if t, err := time.Parse(time.RFC3339, e.Updated); err == nil {
		sig.OccurredAt = t.UTC()
	}
	var guests []string
	if e.Organizer.Email != "" {
		sig.Headers[triage.HeaderOrganizer] = strings.ToLower(e.Organizer.Email)
		sig.Actors = append(sig.Actors, strings.ToLower(e.Organizer.Email))
	}
	for _, a := range e.Attendees {
		if a.Resource || a.Email == "" {
			continue
		}
		email := strings.ToLower(a.Email)
		guests = append(guests, email)
		if email != sig.Headers[triage.HeaderOrganizer] {
			sig.Actors = append(sig.Actors, email)
		}
	}
	if len(guests) > 0 {
		sig.Headers[triage.HeaderAttendees] = strings.Join(guests, ",")
	}
	var b strings.Builder
	if d := strings.TrimSpace(e.Description); d != "" {
		b.WriteString(d + "\n\n")
	}
	line := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\n", k, v)
		}
	}
	line("Status", e.Status)
	line("Start", e.Start.String())
	line("End", e.End.String())
	line("Location", e.Location)
	line("Attendees", strings.Join(guests, ", "))
	sig.Body = strings.TrimSpace(b.String())
	if e.HTMLLink != "" {
		label := "Calendar event"
		if e.Summary != "" {
			label = "Calendar event " + e.Summary
		}
		sig.Links = []ab.Link{{Label: label, Target: e.HTMLLink}}
	}
	return sig
}
