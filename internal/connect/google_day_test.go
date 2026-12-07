package connect

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"
)

// Today's aside reads the person's own Google with no model: the Inbox's
// counts off its label, and the main calendar's events for the day in the
// person's zone, each with the guests and rooms the calendar names.
func TestGoogleDayReadsInboxCountsAndTodaysEvents(t *testing.T) {
	var query url.Values
	mux := http.NewServeMux()
	mux.HandleFunc("/gmail/v1/users/me/labels/INBOX", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, map[string]any{"messagesTotal": 412, "messagesUnread": 9})
	})
	mux.HandleFunc("/calendar/v3/calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		writeJSON(t, w, map[string]any{"items": []map[string]any{
			{
				"id": "e1", "summary": " Standup ", "location": "Room 2",
				"start": map[string]string{"dateTime": "2026-12-02T09:00:00Z"},
				"end":   map[string]string{"dateTime": "2026-12-02T09:30:00Z"},
				"attendees": []map[string]any{
					{"displayName": "Maya", "email": "maya@example.com", "responseStatus": "accepted"},
					{"email": "me@example.com", "self": true, "responseStatus": "needsAction"},
					{"displayName": "Room 2", "email": "room@example.com", "resource": true},
				},
			},
			{"id": "e2", "summary": "Offsite", "start": map[string]string{"date": "2026-12-02"}, "end": map[string]string{"date": "2026-12-03"}},
			{"summary": "no id, left out", "start": map[string]string{"dateTime": "2026-12-02T11:00:00Z"}, "end": map[string]string{"dateTime": "2026-12-02T12:00:00Z"}},
		}})
	})
	fakeService(t, mux)

	now := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	day, err := GoogleDay(context.Background(), &http.Client{}, "UTC", now, GoogleDayReads{Mail: true, Calendar: true})
	if err != nil {
		t.Fatalf("GoogleDay: %v", err)
	}
	if day.Mail == nil || day.Mail.Total != 412 || day.Mail.Unread != 9 {
		t.Fatalf("mail = %+v, want 412 total, 9 unread", day.Mail)
	}
	if got := query.Get("timeMin"); got != "2026-12-02T00:00:00Z" {
		t.Errorf("timeMin = %q, want the day's first moment", got)
	}
	if got := query.Get("timeMax"); got != "2026-12-03T00:00:00Z" {
		t.Errorf("timeMax = %q, want the next day's first moment", got)
	}
	if len(day.Calendar) != 2 {
		t.Fatalf("calendar = %+v, want the two events with ids", day.Calendar)
	}
	standup := day.Calendar[0]
	if standup.ID != "e1" || standup.Summary != "Standup" || standup.Location != "Room 2" || standup.AllDay {
		t.Errorf("standup = %+v", standup)
	}
	if len(standup.Attendees) != 2 || standup.Attendees[0].Name != "Maya" || !standup.Attendees[1].Self || standup.Attendees[1].Name != "me@example.com" {
		t.Errorf("attendees = %+v", standup.Attendees)
	}
	if len(standup.Rooms) != 1 || standup.Rooms[0] != "Room 2" {
		t.Errorf("rooms = %+v", standup.Rooms)
	}
	if !day.Calendar[1].AllDay || day.Calendar[1].Timezone != "UTC" {
		t.Errorf("offsite = %+v, want an all-day event in UTC", day.Calendar[1])
	}
}

// A read the person has turned off is not made: no request, nothing answered.
func TestGoogleDaySkipsAReadThatIsOff(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/gmail/v1/users/me/labels/INBOX", func(w http.ResponseWriter, r *http.Request) {
		t.Error("the Inbox was read while mail reading is off")
	})
	mux.HandleFunc("/calendar/v3/calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, map[string]any{"items": []map[string]any{}})
	})
	fakeService(t, mux)
	day, err := GoogleDay(context.Background(), &http.Client{}, "UTC", time.Now(), GoogleDayReads{Calendar: true})
	if err != nil {
		t.Fatalf("GoogleDay: %v", err)
	}
	if day.Mail != nil {
		t.Errorf("mail = %+v, want none", day.Mail)
	}
	if day.Calendar == nil {
		t.Errorf("calendar = nil, want an empty day")
	}
}

// A half that cannot be read leaves only itself out: a refused Inbox still
// answers the day's calendar.
func TestGoogleDayKeepsTheCalendarWhenTheInboxFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/gmail/v1/users/me/labels/INBOX", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"insufficient scope"}}`, http.StatusForbidden)
	})
	mux.HandleFunc("/calendar/v3/calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, map[string]any{"items": []map[string]any{
			{"id": "e1", "start": map[string]string{"dateTime": "2026-12-02T09:00:00Z"}, "end": map[string]string{"dateTime": "2026-12-02T09:30:00Z"}},
		}})
	})
	fakeService(t, mux)
	day, err := GoogleDay(context.Background(), &http.Client{}, "UTC", time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC), GoogleDayReads{Mail: true, Calendar: true})
	if err != nil {
		t.Fatalf("GoogleDay: %v, want the calendar to stand", err)
	}
	if day.Mail != nil || len(day.Calendar) != 1 {
		t.Errorf("day = %+v, want no mail and one event", day)
	}
}
