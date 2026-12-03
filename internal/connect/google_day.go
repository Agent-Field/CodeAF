package connect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GoogleDayAttendeesMost bounds the guests one event carries, as the org
// Factory's calendar source does.
const GoogleDayAttendeesMost = 50

// googleDayPages bounds how many pages of one day's events are read.
const googleDayPages = 4

// GoogleDayData is the person's own Google account as Today's aside reads it,
// with no model: the Inbox's counts and the main calendar's events today. Its
// wire shape is the org Factory's mail and calendar source rows
// (factory.AfiMailCounts, factory.AfiCalendarEvent), so one view draws both.
// A part not read (its capability off) is absent.
type GoogleDayData struct {
	Mail     *GoogleInbox     `json:"mail_counts,omitempty"`
	Calendar []GoogleDayEvent `json:"calendar_events,omitempty"`
}

type GoogleInbox struct {
	Total  int `json:"total"`
	Unread int `json:"unread"`
}

type GoogleDayEvent struct {
	ID        string              `json:"id"`
	Start     time.Time           `json:"start"`
	End       time.Time           `json:"end"`
	Timezone  string              `json:"timezone"`
	AllDay    bool                `json:"all_day,omitempty"`
	Summary   string              `json:"summary,omitempty"`
	Location  string              `json:"location,omitempty"`
	Attendees []GoogleDayAttendee `json:"attendees,omitempty"`
	Rooms     []string            `json:"rooms,omitempty"`
}

type GoogleDayAttendee struct {
	Name     string `json:"name"`
	Self     bool   `json:"self,omitempty"`
	Response string `json:"response,omitempty"`
}

// GoogleDayReads says which halves to read: the caller drops a half whose read
// capability the person turned off.
type GoogleDayReads struct {
	Mail     bool
	Calendar bool
}

// GoogleDay reads the Inbox's counts (its label's totals) and the main
// calendar's events between the first moment of `now`'s day in `zone` and the
// next day's. The halves stand alone: one that cannot be read (a grant without
// mail, a calendar having a bad minute) is left absent and the other still
// answers; only when every half asked for fails is the error returned.
func GoogleDay(ctx context.Context, client *http.Client, zone string, now time.Time, reads GoogleDayReads) (GoogleDayData, error) {
	var out GoogleDayData
	var errs []error
	if reads.Mail {
		mail, err := googleInbox(ctx, client)
		if err != nil {
			errs = append(errs, err)
		}
		out.Mail = mail
	}
	if reads.Calendar {
		events, err := googleDayEvents(ctx, client, zone, now)
		if err != nil {
			errs = append(errs, err)
		}
		out.Calendar = events
	}
	if out.Mail == nil && out.Calendar == nil && len(errs) > 0 {
		return out, errors.Join(errs...)
	}
	return out, nil
}

func googleInbox(ctx context.Context, client *http.Client) (*GoogleInbox, error) {
	var counts struct {
		Total  *int `json:"messagesTotal"`
		Unread *int `json:"messagesUnread"`
	}
	if err := getJSON(ctx, client, gmailBaseURL+"/users/me/labels/INBOX?fields=messagesTotal,messagesUnread", &counts); err != nil {
		return nil, fmt.Errorf("read the inbox: %w", err)
	}
	if counts.Total == nil || counts.Unread == nil {
		return nil, errors.New("read the inbox: no counts in the answer")
	}
	return &GoogleInbox{Total: *counts.Total, Unread: *counts.Unread}, nil
}

type googleDayTime struct {
	DateTime string `json:"dateTime"`
	Date     string `json:"date"`
}

func (t googleDayTime) parse(loc *time.Location) (time.Time, error) {
	if t.DateTime != "" {
		at, err := time.Parse(time.RFC3339, t.DateTime)
		return at.In(loc), err
	}
	return time.ParseInLocation(time.DateOnly, t.Date, loc)
}

type googleDayGuest struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Self        bool   `json:"self"`
	Resource    bool   `json:"resource"`
	Response    string `json:"responseStatus"`
}

func googleDayEvents(ctx context.Context, client *http.Client, zone string, now time.Time) ([]GoogleDayEvent, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("read the calendar: unknown timezone %q", zone)
	}
	local := now.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	query := url.Values{
		"timeMin": {start.Format(time.RFC3339)}, "timeMax": {end.Format(time.RFC3339)},
		"singleEvents": {"true"}, "orderBy": {"startTime"}, "maxResults": {"250"},
		"fields": {"timeZone,nextPageToken,items(id,summary,location,start(dateTime,date),end(dateTime,date),attendees(displayName,email,self,resource,responseStatus))"},
	}
	out := []GoogleDayEvent{}
	for page := 0; page < googleDayPages; page++ {
		var result struct {
			Next  string `json:"nextPageToken"`
			Zone  string `json:"timeZone"`
			Items []struct {
				ID        string           `json:"id"`
				Summary   string           `json:"summary"`
				Location  string           `json:"location"`
				Start     googleDayTime    `json:"start"`
				End       googleDayTime    `json:"end"`
				Attendees []googleDayGuest `json:"attendees"`
			} `json:"items"`
		}
		if err := getJSON(ctx, client, googleCalendarURL+"/calendars/primary/events?"+query.Encode(), &result); err != nil {
			return nil, fmt.Errorf("read the calendar: %w", err)
		}
		// An all-day date is the calendar's own day, so it is read in the
		// calendar's zone when it names one.
		eventLoc := loc
		if apiLoc, err := time.LoadLocation(result.Zone); result.Zone != "" && result.Zone != "Local" && err == nil {
			eventLoc = apiLoc
		}
		for _, event := range result.Items {
			from, fromErr := event.Start.parse(eventLoc)
			to, toErr := event.End.parse(eventLoc)
			if event.ID == "" || fromErr != nil || toErr != nil || !from.Before(end) || !to.After(start) || to.Before(from) {
				continue
			}
			row := GoogleDayEvent{ID: event.ID, Start: from.In(loc), End: to.In(loc), Timezone: zone, AllDay: event.Start.Date != "",
				Summary: strings.TrimSpace(event.Summary), Location: strings.TrimSpace(event.Location)}
			row.Attendees, row.Rooms = googleDayGuests(event.Attendees)
			out = append(out, row)
		}
		if result.Next == "" {
			return out, nil
		}
		query.Set("pageToken", result.Next)
	}
	return nil, errors.New("read the calendar: too many events today")
}

// googleDayGuests splits an event's attendees into people and rooms, each named
// as the calendar names it; a guest with neither a name nor an address is left out.
func googleDayGuests(guests []googleDayGuest) ([]GoogleDayAttendee, []string) {
	var people []GoogleDayAttendee
	var rooms []string
	for _, guest := range guests {
		name := strings.TrimSpace(guest.DisplayName)
		if name == "" {
			name = strings.TrimSpace(guest.Email)
		}
		switch {
		case name == "":
		case guest.Resource:
			rooms = append(rooms, name)
		case len(people) < GoogleDayAttendeesMost:
			people = append(people, GoogleDayAttendee{Name: name, Self: guest.Self, Response: guest.Response})
		}
	}
	return people, rooms
}
